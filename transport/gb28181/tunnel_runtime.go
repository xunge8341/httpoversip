package gb28181

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type TunnelPacketSender interface {
	EnqueueSend(ctx context.Context, packet *transport.Packet) error
}

func (s *Service) FindPeer(deviceID string) (PeerState, bool) {
	if s == nil {
		return PeerState{}, false
	}
	now := time.Now().UTC()
	s.mu.RLock()
	defer s.mu.RUnlock()
	peer, ok := s.peers[strings.TrimSpace(deviceID)]
	if !ok || peer == nil || !s.isPeerAvailableLocked(peer, now) {
		return PeerState{}, false
	}
	return *peer.Clone(), true
}
func (s *Service) ResolvePeerForTunnel(deviceID string) (PeerState, bool) {
	if s == nil {
		return PeerState{}, false
	}
	trimmed := strings.TrimSpace(deviceID)
	if trimmed == "" {
		return PeerState{}, false
	}
	now := time.Now().UTC()
	s.mu.RLock()
	peer := s.peers[trimmed]
	var snapshot *PeerState
	if peer != nil {
		snapshot = peer.Clone()
	}
	configured, hasConfigured := s.resolveConfiguredPeerLocked(trimmed)
	s.mu.RUnlock()
	if snapshot == nil {
		if !hasConfigured {
			return PeerState{}, false
		}
		fallback := PeerState{
			DeviceID:     firstNonEmpty(strings.TrimSpace(configured.DeviceID), strings.TrimSpace(configured.NodeID), trimmed),
			Transport:    firstNonEmpty(strings.TrimSpace(configured.Transport), "udp"),
			RemoteAddr:   firstNonEmpty(strings.TrimSpace(configured.RemoteAddr), strings.TrimSpace(configured.CallbackAddr)),
			CallbackAddr: firstNonEmpty(strings.TrimSpace(configured.CallbackAddr), strings.TrimSpace(configured.RemoteAddr)),
		}
		if strings.TrimSpace(fallback.RemoteAddr) == "" && strings.TrimSpace(fallback.CallbackAddr) == "" {
			return PeerState{}, false
		}
		return fallback, true
	}
	if !snapshot.RegisterExpiresAt.IsZero() && now.After(snapshot.RegisterExpiresAt) {
		return PeerState{}, false
	}
	if status := strings.TrimSpace(snapshot.LastKeepaliveStatus); status != "" && !strings.EqualFold(status, "OK") {
		return PeerState{}, false
	}
	if hasConfigured {
		snapshot.Transport = firstNonEmpty(strings.TrimSpace(snapshot.Transport), strings.TrimSpace(configured.Transport), "udp")
		snapshot.RemoteAddr = firstNonEmpty(strings.TrimSpace(snapshot.RemoteAddr), strings.TrimSpace(configured.RemoteAddr), strings.TrimSpace(configured.CallbackAddr))
		snapshot.CallbackAddr = firstNonEmpty(strings.TrimSpace(snapshot.CallbackAddr), strings.TrimSpace(configured.CallbackAddr), strings.TrimSpace(configured.RemoteAddr), strings.TrimSpace(snapshot.RemoteAddr))
	} else {
		snapshot.Transport = firstNonEmpty(strings.TrimSpace(snapshot.Transport), "udp")
		snapshot.CallbackAddr = firstNonEmpty(strings.TrimSpace(snapshot.CallbackAddr), strings.TrimSpace(snapshot.RemoteAddr))
		snapshot.RemoteAddr = firstNonEmpty(strings.TrimSpace(snapshot.RemoteAddr), strings.TrimSpace(snapshot.CallbackAddr))
	}
	if strings.TrimSpace(snapshot.DeviceID) == "" {
		snapshot.DeviceID = trimmed
	}
	if strings.TrimSpace(snapshot.RemoteAddr) == "" && strings.TrimSpace(snapshot.CallbackAddr) == "" {
		return PeerState{}, false
	}
	return *snapshot, true
}

func (s *Service) peerFreshnessTTL() time.Duration {
	if s == nil {
		return 30 * time.Second
	}
	ttl := s.cfg.KeepaliveTTL
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	if hb := s.cfg.HeartbeatInterval * 3; hb > ttl {
		ttl = hb
	}
	if ttl < 30*time.Second {
		ttl = 30 * time.Second
	}
	return ttl
}

func (s *Service) isPeerAvailableLocked(peer *PeerState, now time.Time) bool {
	if peer == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !peer.RegisterExpiresAt.IsZero() && now.After(peer.RegisterExpiresAt) {
		return false
	}
	if status := strings.TrimSpace(peer.LastKeepaliveStatus); status != "" && !strings.EqualFold(status, "OK") {
		return false
	}
	freshnessTTL := s.peerFreshnessTTL()
	if !peer.LastKeepaliveAt.IsZero() {
		return now.Sub(peer.LastKeepaliveAt) <= freshnessTTL
	}
	if !peer.LastRegisterAt.IsZero() {
		return now.Sub(peer.LastRegisterAt) <= freshnessTTL
	}
	return false
}

func (s *Service) RegisterResponseWaiter(requestID string) (<-chan gb28181profile.DeviceControl, func(), error) {
	if s == nil {
		return nil, nil, fmt.Errorf("nil gb28181 service")
	}
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" {
		return nil, nil, fmt.Errorf("empty request id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.responseWaiters[trimmed]; exists {
		return nil, nil, fmt.Errorf("response waiter already exists request_id=%s", trimmed)
	}
	if s.cfg.MaxResponseWaiters > 0 && len(s.responseWaiters) >= s.cfg.MaxResponseWaiters {
		return nil, nil, fmt.Errorf("response waiter quota exceeded max=%d", s.cfg.MaxResponseWaiters)
	}
	ch := make(chan gb28181profile.DeviceControl, 1)
	s.responseWaiters[trimmed] = ch
	released := false
	release := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if released {
			return
		}
		released = true
		delete(s.responseWaiters, trimmed)
		close(ch)
	}
	return ch, release, nil
}

func (s *Service) deliverResponse(control gb28181profile.DeviceControl) {
	if s == nil {
		return
	}
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	ch := s.responseWaiters[requestID]
	s.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- control:
	default:
	}
}

func (s *Service) BuildTunnelPacket(peer PeerState, control gb28181profile.DeviceControl) (*transport.Packet, error) {
	if s == nil {
		return nil, fmt.Errorf("nil gb28181 service")
	}
	deviceID := firstNonEmptyString(strings.TrimSpace(peer.DeviceID), strings.TrimSpace(control.DeviceID))
	if deviceID == "" {
		return nil, fmt.Errorf("missing device id")
	}
	controlForWire := control
	promotedHeaders := siphonPromotedTransferHeaders(&controlForWire)
	controlForWire = compactControlForWire(controlForWire)
	var payload []byte
	var err error
	if isCompactControlOnlyWireControl(control) {
		payload = nil
	} else {
		payload, err = gb28181profile.Marshal(controlForWire)
		if err != nil {
			return nil, fmt.Errorf("marshal tunnel control: %w", err)
		}
	}
	requestURI := buildRequestURI(deviceID, peer)
	localNode := s.LocalNode()
	localUser := firstNonEmptyString(strings.TrimSpace(localNode.DeviceID), strings.TrimSpace(localNode.NodeID), "gateway")
	localHost := hostPart(firstNonEmptyString(localNode.ContactHost, localNode.SIPIP, localNode.NodeID, "gateway.local"))
	fromURI := fmt.Sprintf("<sip:%s@%s>;tag=%s", localUser, localHost, firstNonEmptyString(strings.TrimSpace(localNode.PreferredTag), "up"))
	toURI := fmt.Sprintf("<sip:%s@%s>", deviceID, hostPart(firstNonEmptyString(peer.RemoteAddr, peer.CallbackAddr, deviceID)))
	contactURI := fmt.Sprintf("<sip:%s@%s>", localUser, localHost)
	method := "MESSAGE"
	if shouldUseInviteForControl(s.cfg, control) {
		method = "INVITE"
	}
	callID := tunnelCallID(control)
	contentType := gb28181profile.ContentType
	if len(payload) == 0 {
		contentType = ""
	}
	message := transport.SIPRequestMessage{Method: method, RequestURI: requestURI, From: fromURI, To: toURI, Contact: contactURI, CallID: callID, CSeq: fmt.Sprintf("1 %s", method), Transport: firstNonEmptyString(strings.TrimSpace(peer.Transport), strings.TrimSpace(localNode.Transport), "udp"), LocalAddr: peer.LocalTransportAddr(), PeerAddr: firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr), Profile: transport.ProfileGB28181, ContentType: contentType, Body: payload, SessionID: strings.TrimSpace(control.RequestID)}
	packet, err := transport.BuildSIPRequestPacket(message)
	if err != nil {
		return nil, err
	}
	packet.Attrs[transport.AttrGB28181] = gb28181profile.Meta{MessageType: "request", Method: method, RequestURI: requestURI, CmdType: strings.TrimSpace(control.CmdType), DeviceID: deviceID, TunnelStage: strings.TrimSpace(control.TunnelStage), RequestID: strings.TrimSpace(control.RequestID), BodyEncoding: strings.TrimSpace(control.BodyEncoding), ChunkIndex: control.ChunkIndex, ChunkTotal: control.ChunkTotal}
	packet.Attrs[transport.AttrRequestID] = strings.TrimSpace(control.RequestID)
	packet.Attrs[transport.AttrTunnelStage] = strings.TrimSpace(control.TunnelStage)
	s.rememberInlineAckExpectation(callID, control)
	applyTunnelControlQoS(packet, control)
	for _, header := range promotedHeaders {
		key := strings.TrimSpace(header.Key)
		if key == "" || strings.TrimSpace(header.Value) == "" {
			continue
		}
		packet.Headers[key] = []string{strings.TrimSpace(header.Value)}
	}
	decorateCompactControlRequestHeaders(packet, control)
	if token := strings.TrimSpace(s.cfg.AuthToken); token != "" {
		packet.Attrs[transport.AttrAuthToken] = token
		packet.Headers["Authorization"] = []string{token}
	}
	if method == "INVITE" {
		s.RememberPendingInvite(PendingInvite{CallID: callID, RequestID: strings.TrimSpace(control.RequestID), IntentID: strings.TrimSpace(control.IntentID), DeviceID: deviceID, LocalURI: fromURI, RemoteURI: toURI, ContactURI: contactURI, LocalTag: firstNonEmptyString(strings.TrimSpace(localNode.PreferredTag), "up"), RemoteTarget: firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr), Transport: firstNonEmptyString(strings.TrimSpace(peer.Transport), strings.TrimSpace(localNode.Transport), "udp"), CSeq: 1, CreatedAt: time.Now().UTC()})
	}
	return packet, nil
}

func applyTunnelControlQoS(packet *transport.Packet, control gb28181profile.DeviceControl) {
	if packet == nil {
		return
	}
	stage := strings.TrimSpace(control.TunnelStage)
	packet.Attrs[transport.AttrReliable] = true
	packet.Attrs[transport.AttrPriority] = 10
	switch stage {
	case "RequestTransferOpen", "RequestTransferClose", "RequestUploadTransferOpen", "RequestUploadTransferClose", TunnelStageResponseStart, TunnelStageResponseEnd, TunnelStageRequestRepairHint, TunnelStageResponseRepairHint:
		// Open/close control packets are latency-sensitive and already have SIP-level
		// acknowledgement plus request-scope timeout handling. Do not let channel ARQ
		// and normal priority batching delay them behind unrelated traffic.
		packet.Attrs[transport.AttrReliable] = false
		packet.Attrs[transport.AttrPriority] = 1
	}
}

func tunnelCallID(control gb28181profile.DeviceControl) string {
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return fmt.Sprintf("call-%d", time.Now().UnixNano())
	}
	if !isCompactControlOnlyWireControl(control) {
		return requestID
	}
	if isCompactTransferManagementResponse(control) {
		return requestID
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(requestID))
	prefix := "tx"
	switch strings.TrimSpace(control.TunnelStage) {
	case "RequestTransferOpen":
		prefix = "xo"
	case "RequestTransferClose":
		prefix = "xc"
	case "RequestUploadTransferOpen":
		prefix = "uo"
	case "RequestUploadTransferChunk":
		prefix = "uk"
	case "RequestUploadTransferClose":
		prefix = "uc"
	}
	return fmt.Sprintf("%s-%x", prefix, h.Sum64())
}

func (s *Service) ExecuteTunnelPlan(ctx context.Context, sender TunnelPacketSender, peer PeerState, plan *FragmentPlan, expectInlineResponse bool, waitTimeout time.Duration) (*http.Response, error) {
	if s == nil {
		return nil, fmt.Errorf("nil gb28181 service")
	}
	if sender == nil {
		return nil, fmt.Errorf("tunnel sender is not configured")
	}
	if plan == nil {
		return nil, fmt.Errorf("nil fragment plan")
	}
	requestID := strings.TrimSpace(plan.Control.RequestID)
	if requestID == "" {
		return nil, fmt.Errorf("tunnel control request id is empty")
	}
	controls := controlsFromPlan(plan)
	s.beginTunnelTransaction(requestID, peer, plan, waitTimeout)
	var responseCh <-chan gb28181profile.DeviceControl
	var release func()
	var err error
	if expectInlineResponse {
		responseCh, release, err = s.RegisterResponseWaiter(requestID)
		if err != nil {
			s.failTunnelTransaction(requestID, err)
			return nil, err
		}
		defer release()
	}
	for _, control := range controls {
		s.markTunnelTransactionStage(requestID, control.TunnelStage, control)
		packet, buildErr := s.BuildTunnelPacket(peer, control)
		if buildErr != nil {
			s.failTunnelTransaction(requestID, buildErr)
			return nil, buildErr
		}
		if sendErr := sender.EnqueueSend(ctx, packet); sendErr != nil {
			err = fmt.Errorf("enqueue tunnel packet stage=%s: %w", control.TunnelStage, sendErr)
			s.failTunnelTransaction(requestID, err)
			return nil, err
		}
	}
	if !expectInlineResponse {
		return acceptedTunnelResponse(requestID), nil
	}
	if waitTimeout <= 0 {
		if plan.Control.PendingWindowMS > 0 {
			waitTimeout = time.Duration(plan.Control.PendingWindowMS) * time.Millisecond
		} else {
			waitTimeout = 30 * time.Second
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, waitTimeout)
	defer cancel()
	ticker := time.NewTicker(computeWaitKeepaliveInterval(s.cfg.HeartbeatInterval, plan.Control.PendingWindowMS, waitTimeout))
	defer ticker.Stop()
	for {
		select {
		case <-waitCtx.Done():
			err = waitCtx.Err()
			s.failTunnelTransaction(requestID, err)
			return nil, err
		case <-ticker.C:
			if !shouldEmitTunnelKeepalive(plan.Control, waitTimeout) {
				continue
			}
			keepalive := buildTunnelKeepaliveControl(plan.Control)
			packet, buildErr := s.BuildTunnelPacket(peer, keepalive)
			if buildErr != nil {
				continue
			}
			if sendErr := sender.EnqueueSend(waitCtx, packet); sendErr == nil {
				s.markTunnelTransactionKeepalive(requestID)
			}
		case control, ok := <-responseCh:
			if !ok {
				err = fmt.Errorf("tunnel response waiter closed")
				s.failTunnelTransaction(requestID, err)
				return nil, err
			}
			control = normalizeTunnelPlanResponse(plan.Control, control)
			if validationErr := validateTunnelPlanResponse(plan.Control, control); validationErr != nil {
				s.failTunnelTransaction(requestID, validationErr)
				return nil, validationErr
			}
			if isRepairHintStage(control.TunnelStage) {
				missing := parseRepairHint(control)
				s.markTunnelTransactionRepairHint(requestID, missing, control.TunnelStage)
				if strings.TrimSpace(control.TunnelStage) == TunnelStageRequestRepairHint {
					resent, resendErr := s.resendRequestedChunks(waitCtx, sender, peer, plan, missing)
					if resendErr != nil {
						s.failTunnelTransaction(requestID, resendErr)
						return nil, resendErr
					}
					if resent > 0 {
						s.markTunnelTransactionRepairResend(requestID, missing)
						if s.reliability != nil {
							s.reliability.observeRepairResend(resent)
						}
						continue
					}
				}
				continue
			}
			s.completeTunnelTransaction(requestID, &control)
			return httpResponseFromControl(control)
		}
	}
}

func computeWaitKeepaliveInterval(heartbeat time.Duration, pendingWindowMS int, waitTimeout time.Duration) time.Duration {
	if heartbeat > 0 {
		if heartbeat < 2*time.Second {
			return 2 * time.Second
		}
		return heartbeat
	}
	if pendingWindowMS > 0 {
		interval := time.Duration(pendingWindowMS) * time.Millisecond / 3
		if interval < 2*time.Second {
			interval = 2 * time.Second
		}
		if interval > 10*time.Second {
			interval = 10 * time.Second
		}
		return interval
	}
	if waitTimeout >= 20*time.Second {
		return 5 * time.Second
	}
	return 3 * time.Second
}

func (s *Service) limitRepairChunkIndexes(requestID string, missing []int) []int {
	if s == nil {
		return normalizeChunkIndexes(missing)
	}
	missing = normalizeChunkIndexes(missing)
	if len(missing) == 0 {
		return nil
	}
	maxReplay := s.effectiveResiliencePolicy().MaxReplayChunksPerTxn
	if maxReplay <= 0 {
		return missing
	}
	requestID = strings.TrimSpace(requestID)
	used := 0
	s.mu.RLock()
	if item := s.transactions[requestID]; item != nil {
		used = item.RepairResendCount
	}
	s.mu.RUnlock()
	remaining := maxReplay - used
	if remaining <= 0 {
		s.markTunnelTransactionRepairReplaySuppressed(requestID, len(missing))
		if s.reliability != nil {
			s.reliability.observeRepairReplaySuppressed(len(missing))
		}
		return nil
	}
	if len(missing) <= remaining {
		return missing
	}
	suppressed := len(missing) - remaining
	s.markTunnelTransactionRepairReplaySuppressed(requestID, suppressed)
	if s.reliability != nil {
		s.reliability.observeRepairReplaySuppressed(suppressed)
	}
	return append([]int(nil), missing[:remaining]...)
}

func shouldEmitTunnelKeepalive(control gb28181profile.DeviceControl, waitTimeout time.Duration) bool {
	if control.PendingWindowMS > 0 {
		return true
	}
	return waitTimeout >= 15*time.Second
}

func buildTunnelKeepaliveControl(base gb28181profile.DeviceControl) gb28181profile.DeviceControl {
	return gb28181profile.DeviceControl{
		CmdType:         firstNonEmptyString(strings.TrimSpace(base.CmdType), "DeviceControl"),
		TunnelStage:     TunnelStageKeepalive,
		RequestID:       strings.TrimSpace(base.RequestID),
		IntentID:        strings.TrimSpace(base.IntentID),
		RelatedCode:     strings.TrimSpace(base.RelatedCode),
		DeviceID:        strings.TrimSpace(base.DeviceID),
		ResponseMode:    firstNonEmptyString(strings.TrimSpace(base.ResponseMode), "inline"),
		PendingWindowMS: base.PendingWindowMS,
	}
}

func controlsFromPlan(plan *FragmentPlan) []gb28181profile.DeviceControl {
	if plan == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(plan.Mode), "fragmented") {
		out := make([]gb28181profile.DeviceControl, 0, len(plan.Chunks)+2)
		out = append(out, plan.Start)
		out = append(out, plan.Chunks...)
		out = append(out, plan.Commit)
		return out
	}
	return []gb28181profile.DeviceControl{plan.Control}
}

func (s *Service) resendRequestedChunks(ctx context.Context, sender TunnelPacketSender, peer PeerState, plan *FragmentPlan, missing []int) (int, error) {
	if s == nil || sender == nil || plan == nil {
		return 0, nil
	}
	if !strings.EqualFold(strings.TrimSpace(plan.Mode), "fragmented") || len(plan.Chunks) == 0 {
		return 0, nil
	}
	missing = s.limitRepairChunkIndexes(strings.TrimSpace(plan.Control.RequestID), normalizeChunkIndexes(missing))
	if len(missing) == 0 {
		return 0, nil
	}
	resent := 0
	for _, idx := range missing {
		if idx <= 0 || idx > len(plan.Chunks) {
			continue
		}
		control := plan.Chunks[idx-1]
		packet, err := s.BuildTunnelPacket(peer, control)
		if err != nil {
			return resent, err
		}
		if err := sender.EnqueueSend(ctx, packet); err != nil {
			return resent, fmt.Errorf("repair resend chunk=%d: %w", idx, err)
		}
		resent++
	}
	if resent > 0 {
		commitPacket, err := s.BuildTunnelPacket(peer, plan.Commit)
		if err != nil {
			return resent, err
		}
		if err := sender.EnqueueSend(ctx, commitPacket); err != nil {
			return resent, fmt.Errorf("repair resend commit: %w", err)
		}
	}
	return resent, nil
}

func httpResponseFromControl(control gb28181profile.DeviceControl) (*http.Response, error) {
	if strings.EqualFold(strings.TrimSpace(control.BodyContentType), gb28181profile.OpaqueResponseContentType) {
		envelope, err := gb28181profile.DecodeOpaqueResponse(control)
		if err != nil {
			return nil, fmt.Errorf("decode strict-boundary response envelope: %w", err)
		}
		statusCode := envelope.StatusCode
		if statusCode <= 0 {
			statusCode = http.StatusOK
		}
		headers := http.Header(envelope.Headers)
		if strings.TrimSpace(envelope.BodyContentType) != "" && headers.Get("Content-Type") == "" {
			headers.Set("Content-Type", strings.TrimSpace(envelope.BodyContentType))
		}
		if len(envelope.Body) > 0 {
			headers.Set("Content-Length", fmt.Sprintf("%d", len(envelope.Body)))
		}
		return &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, firstNonEmptyString(strings.TrimSpace(envelope.Reason), http.StatusText(statusCode))), Header: headers, Body: io.NopCloser(bytes.NewReader(envelope.Body)), ContentLength: int64(len(envelope.Body))}, nil
	}
	statusCode := control.StatusCode
	if statusCode <= 0 {
		statusCode = http.StatusOK
	}
	payload := []byte(nil)
	if strings.TrimSpace(control.BodyBase64) != "" {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(control.BodyBase64))
		if err != nil {
			return nil, fmt.Errorf("decode tunnel response body: %w", err)
		}
		payload, err = gb28181profile.DecodeTransportBody(decoded, strings.TrimSpace(control.BodyEncoding))
		if err != nil {
			return nil, fmt.Errorf("decode tunnel response payload: %w", err)
		}
	}
	headers := http.Header{}
	for _, header := range control.Headers {
		key := strings.TrimSpace(header.Key)
		if key != "" {
			headers.Add(key, header.Value)
		}
	}
	if strings.TrimSpace(control.BodyContentType) != "" {
		headers.Set("Content-Type", strings.TrimSpace(control.BodyContentType))
	}
	if len(payload) > 0 {
		headers.Set("Content-Length", fmt.Sprintf("%d", len(payload)))
	}
	return &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, firstNonEmptyString(strings.TrimSpace(control.Reason), http.StatusText(statusCode))), Header: headers, Body: io.NopCloser(bytes.NewReader(payload)), ContentLength: int64(len(payload))}, nil
}

func controlHeaderValue(control gb28181profile.DeviceControl, key string) string {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ""
	}
	for _, item := range control.Headers {
		if strings.EqualFold(strings.TrimSpace(item.Key), trimmed) {
			return strings.TrimSpace(item.Value)
		}
	}
	for _, item := range control.RequestMetadata {
		if strings.EqualFold(strings.TrimSpace(item.Key), trimmed) {
			return strings.TrimSpace(item.Value)
		}
	}
	return ""
}

func parseContentLength(value string) int64 {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0
	}
	n, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func fallbackTransferTotalLength(request gb28181profile.DeviceControl, response gb28181profile.DeviceControl) int64 {
	if total := parseContentLength(controlHeaderValue(response, "X-HOS-Transfer-Total-Length")); total > 0 {
		return total
	}
	if strings.EqualFold(strings.TrimSpace(controlHeaderValue(response, "X-HOS-Transfer-Direction")), "upload") {
		return 0
	}
	rawQuery := strings.TrimSpace(request.RawQuery)
	if rawQuery == "" {
		if path := strings.TrimSpace(request.RequestPath); strings.Contains(path, "?") {
			rawQuery = path[strings.Index(path, "?")+1:]
		}
	}
	if rawQuery == "" {
		return 0
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return 0
	}
	return parseContentLength(values.Get("bytes"))
}

func ensureControlHeader(control *gb28181profile.DeviceControl, key, value string) {
	if control == nil {
		return
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return
	}
	for i := range control.Headers {
		if strings.EqualFold(strings.TrimSpace(control.Headers[i].Key), key) {
			if strings.TrimSpace(control.Headers[i].Value) == "" {
				control.Headers[i].Value = value
			}
			return
		}
	}
	control.Headers = append(control.Headers, gb28181profile.HeaderKV{Key: key, Value: value})
}

func normalizeTunnelPlanResponse(request gb28181profile.DeviceControl, response gb28181profile.DeviceControl) gb28181profile.DeviceControl {
	if strings.TrimSpace(request.TunnelStage) == "RequestTransferOpen" {
		if strings.TrimSpace(controlHeaderValue(response, "X-HOS-Transfer-Session-ID")) == "" {
			if fallback := strings.TrimSpace(derivedTransferSessionID(request, response)); fallback != "" {
				ensureControlHeader(&response, "X-HOS-Transfer-Session-ID", fallback)
			}
		}
		if fallbackTotal := fallbackTransferTotalLength(request, response); fallbackTotal > 0 {
			ensureControlHeader(&response, "X-HOS-Transfer-Total-Length", strconv.FormatInt(fallbackTotal, 10))
			ensureControlHeader(&response, "X-HOS-Session-Total-Length-Mode", "known")
		} else if strings.TrimSpace(controlHeaderValue(response, "X-HOS-Session-Total-Length-Mode")) == "" {
			ensureControlHeader(&response, "X-HOS-Session-Total-Length-Mode", "unknown")
		}
		ensureControlHeader(&response, "X-HOS-Session-Control-Version", "v1")
		ensureControlHeader(&response, "X-HOS-Session-Control-Type", "SessionOpenAck")
		ensureControlHeader(&response, "X-HOS-Session-Control-Status", "accepted")
		ensureControlHeader(&response, "X-HOS-Session-Request-ID", strings.TrimSpace(request.RequestID))
		ensureControlHeader(&response, "X-HOS-Session-ID", firstNonEmpty(controlHeaderValue(response, "X-HOS-Transfer-Session-ID"), derivedTransferSessionID(request, response)))
		ensureControlHeader(&response, "X-HOS-Session-Implicit-Establish", "1")
	}
	return response
}

func derivedTransferSessionID(request gb28181profile.DeviceControl, response gb28181profile.DeviceControl) string {
	switch strings.TrimSpace(request.TunnelStage) {
	case "RequestTransferOpen", "RequestUploadTransferOpen":
	default:
		return ""
	}
	requestID := strings.TrimSpace(request.RequestID)
	if requestID == "" {
		return ""
	}
	total := parseContentLength(controlHeaderValue(response, "X-HOS-Transfer-Total-Length"))
	basis := requestID
	if total > 0 {
		basis += fmt.Sprintf("|%d", total)
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(basis))
	return fmt.Sprintf("ts-%x", h.Sum64())
}

func validateTunnelPlanResponse(request gb28181profile.DeviceControl, response gb28181profile.DeviceControl) error {
	stage := strings.TrimSpace(request.TunnelStage)
	if stage == "" || isRepairHintStage(strings.TrimSpace(response.TunnelStage)) {
		return nil
	}
	if strings.TrimSpace(response.TunnelStage) != TunnelStageResponseEnd {
		return nil
	}
	statusCode := response.StatusCode
	if statusCode <= 0 {
		statusCode = http.StatusOK
	}
	if statusCode >= 400 {
		return nil
	}
	switch stage {
	case "RequestTransferOpen":
		if strings.TrimSpace(controlHeaderValue(response, "X-HOS-Transfer-Session-ID")) == "" {
			if strings.TrimSpace(derivedTransferSessionID(request, response)) == "" {
				return fmt.Errorf("transfer open response missing session id request_id=%s", strings.TrimSpace(request.RequestID))
			}
		}
		total := parseContentLength(controlHeaderValue(response, "X-HOS-Transfer-Total-Length"))
		if total <= 0 && !strings.EqualFold(strings.TrimSpace(controlHeaderValue(response, "X-HOS-Transfer-Direction")), "upload") {
			if strings.EqualFold(strings.TrimSpace(controlHeaderValue(response, "X-HOS-Session-Control-Type")), "SessionOpenAck") && strings.EqualFold(strings.TrimSpace(controlHeaderValue(response, "X-HOS-Session-Control-Status")), "accepted") {
				if strings.EqualFold(strings.TrimSpace(controlHeaderValue(response, "X-HOS-Session-Total-Length-Mode")), "unknown") || strings.EqualFold(strings.TrimSpace(controlHeaderValue(response, "X-HOS-Session-Implicit-Establish")), "1") {
					return nil
				}
			}
			return fmt.Errorf("transfer open response missing positive total length request_id=%s", strings.TrimSpace(request.RequestID))
		}
	}
	return nil
}

func acceptedTunnelResponse(requestID string) *http.Response {
	body := fmt.Sprintf(`{"request_id":%q,"status":"accepted"}`+"\n", requestID)
	return &http.Response{StatusCode: http.StatusAccepted, Status: fmt.Sprintf("%d %s", http.StatusAccepted, http.StatusText(http.StatusAccepted)), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
}

func buildRequestURI(deviceID string, peer PeerState) string {
	return fmt.Sprintf("sip:%s@%s", strings.TrimSpace(deviceID), hostPart(firstNonEmptyString(peer.RemoteAddr, peer.CallbackAddr, deviceID)))
}

func hostPart(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return "invalid"
	}
	if strings.Contains(trimmed, "@") {
		parts := strings.SplitN(trimmed, "@", 2)
		trimmed = parts[1]
	}
	if idx := strings.Index(trimmed, ";"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if idx := strings.Index(trimmed, ":"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.Trim(trimmed, "<>")
	if trimmed == "" {
		return "invalid"
	}
	return trimmed
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func shouldUseInviteForControl(cfg ServiceConfig, control gb28181profile.DeviceControl) bool {
	if !strings.EqualFold(strings.TrimSpace(control.CmdType), "DeviceControl") {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(cfg.RequestInitiator), "invite") {
		return false
	}
	stage := strings.TrimSpace(control.TunnelStage)
	return stage == "" || stage == TunnelStageRequest || stage == TunnelStageRequestFragmentStart || stage == TunnelStageRequestIntentPull
}
