package gb28181

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type TunnelRequestHandler interface {
	HandleTunnelRequest(ctx context.Context, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error)
}

type tunnelReplyBuildError struct {
	err error
}

func (e *tunnelReplyBuildError) Error() string {
	if e == nil || e.err == nil {
		return "build tunnel reply failed"
	}
	return e.err.Error()
}

func (e *tunnelReplyBuildError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

type PacketProcessor struct {
	service        *Service
	logger         *slog.Logger
	requestHandler TunnelRequestHandler
	sender         TunnelPacketSender
}

func NewPacketProcessor(service *Service, logger *slog.Logger) *PacketProcessor {
	return &PacketProcessor{service: service, logger: ensureLogger(logger)}
}

func (p *PacketProcessor) WithTunnelExecution(handler TunnelRequestHandler, sender TunnelPacketSender) *PacketProcessor {
	if p == nil {
		return nil
	}
	p.requestHandler = handler
	p.sender = sender
	return p
}

func (p *PacketProcessor) Name() string { return "gb28181_packet_processor" }
func (p *PacketProcessor) Match(packet *transport.Packet) bool {
	return packet != nil && packet.Protocol == transport.ProtocolSIP && (packet.Profile == transport.ProfileGB28181 || looksLikeGB28181SignalPacket(packet))
}

func (p *PacketProcessor) Handle(ctx context.Context, packet *transport.Packet) ([]*transport.Packet, error) {
	if p == nil || p.service == nil {
		return nil, fmt.Errorf("gb28181 packet processor is not initialized")
	}
	if packet == nil {
		return nil, nil
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	if packet.Profile != transport.ProfileGB28181 && looksLikeGB28181SignalPacket(packet) {
		packet.Profile = transport.ProfileGB28181
		packet.EnsureInitialized()
		packet.Attrs[transport.AttrProfile] = string(transport.ProfileGB28181)
		if p.logger != nil {
			p.logger.Info("gb28181 profile inferred", "peer", packet.PeerAddr, "method", firstNonEmpty(transport.AttrString(packet.Attrs, transport.AttrMethod), methodFromCSeq(packet.Header("CSeq"))), "request_uri", transport.AttrString(packet.Attrs, transport.AttrRequestURI))
		}
	}
	messageType := strings.ToLower(strings.TrimSpace(transport.AttrString(packet.Attrs, transport.AttrMessageType)))
	if p.logger != nil && packet.Protocol == transport.ProtocolSIP {
		p.logger.Info("gb28181 sip packet received", "peer", packet.PeerAddr, "message_type", messageType, "method", firstNonEmpty(transport.AttrString(packet.Attrs, transport.AttrMethod), methodFromCSeq(packet.Header("CSeq"))), "request_uri", transport.AttrString(packet.Attrs, transport.AttrRequestURI), "from", packet.Header("From"), "to", packet.Header("To"), "profile", packet.Profile)
	}
	if messageType == "response" {
		return p.handleResponse(packet)
	}
	meta := packetMeta(packet)
	method := strings.TrimSpace(meta.Method)
	cmdType := strings.TrimSpace(meta.CmdType)
	controlFallback := inferDeviceControlFallback(packet, meta)
	if fallbackControl, ok := inferCompactControlRequest(packet); ok {
		controlFallback = true
		meta.CmdType = "DeviceControl"
		meta.TunnelStage = fallbackControl.TunnelStage
		meta.RequestID = fallbackControl.RequestID
		if strings.TrimSpace(fallbackControl.Method) != "" {
			method = strings.TrimSpace(fallbackControl.Method)
		}
		cmdType = "DeviceControl"
	}
	responses := make([]*transport.Packet, 0, 4)
	switch {
	case strings.EqualFold(method, "REGISTER"):
		if challenge, ok := p.buildRegisterChallengeResponse(packet, meta); ok {
			return []*transport.Packet{challenge}, nil
		}
		p.handleRegister(packet, meta)
	case strings.EqualFold(method, "SUBSCRIBE"):
		notifyPackets, err := p.handleSubscribe(packet)
		if err != nil {
			return nil, err
		}
		responses = append(responses, notifyPackets...)
	case strings.EqualFold(method, "INVITE") || strings.EqualFold(cmdType, "DeviceControl") || controlFallback:
		if controlFallback {
			transport.LogBusinessEvent(p.logger, "control_request_compact_inferred", "method", method, "request_id", firstNonEmpty(strings.TrimSpace(meta.RequestID), strings.TrimSpace(getControlHeader(packet, controlRequestIDHeader, legacyControlRequestIDHeader)), strings.TrimSpace(packet.Header("Call-ID")), transport.AttrString(packet.Attrs, transport.AttrRequestID)), "tunnel_stage", firstNonEmpty(strings.TrimSpace(meta.TunnelStage), inferTransferManagementStage(packet), transport.AttrString(packet.Attrs, transport.AttrTunnelStage)), "peer", packet.PeerAddr)
		}
		var inlineAck *gb28181profile.DeviceControl
		tunnelPackets, inlineAck, err := p.handleControlPacket(ctx, packet)
		if err != nil {
			return nil, err
		}
		responses = append(responses, tunnelPackets...)
		if inlineAck != nil {
			packet.EnsureInitialized()
			packet.Attrs["gb28181_inline_ack"] = *inlineAck
		}
	case strings.EqualFold(cmdType, "Keepalive"):
		if err := p.handleKeepalive(packet); err != nil {
			return nil, err
		}
	case strings.EqualFold(cmdType, "Catalog"):
		if strings.EqualFold(method, "NOTIFY") {
			if err := p.handleCatalog(packet); err != nil {
				return nil, err
			}
		} else {
			if err := p.handleCatalogQuery(packet); err != nil {
				return nil, err
			}
		}
	default:
		if strings.EqualFold(method, "MESSAGE") && len(packet.Payload) > 0 {
			transport.LogBusinessEvent(p.logger, "control_request_ignored", "method", method, "cmd_type", cmdType, "peer", packet.PeerAddr, "payload_preview", trimPreview(packet.Payload, 160))
		}
		return nil, nil
	}
	response, err := transport.BuildSIPResponsePacket(packet, 200, "OK")
	if err != nil {
		return nil, err
	}
	p.decorateSuccessResponse(packet, response)
	if ack, ok := packet.Attrs["gb28181_inline_ack"].(gb28181profile.DeviceControl); ok {
		decorateControlAckResponse(response, ack)
	}
	responses = append([]*transport.Packet{response}, responses...)
	return responses, nil
}

func (p *PacketProcessor) handleResponse(packet *transport.Packet) ([]*transport.Packet, error) {
	meta := packetMeta(packet)
	statusCode := transport.AttrInt(packet.Attrs, transport.AttrStatusCode, meta.StatusCode)
	method := methodFromCSeq(packet.Header("CSeq"))
	if statusCode == 401 && method == "REGISTER" {
		if err := p.handleRegisterChallengeResponse(context.Background(), packet); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if statusCode/100 != 2 {
		return nil, nil
	}
	switch method {
	case "INVITE":
		callID := firstNonEmpty(packet.Header("Call-ID"), transport.AttrString(packet.Attrs, transport.AttrSessionID), packet.SessionID)
		pending, ok := p.service.ConsumePendingInvite(callID)
		if !ok || p.sender == nil {
			return nil, nil
		}
		if strings.TrimSpace(pending.IntentID) != "" {
			p.service.MarkReverseProxyIntentInviteAcked(strings.TrimSpace(pending.IntentID))
		}
		ack, err := p.service.BuildACKPacket(pending, packet)
		if err != nil {
			return nil, err
		}
		return []*transport.Packet{ack}, nil
	case "REGISTER":
		p.handleRegisterResponse(packet)
	case "SUBSCRIBE":
		p.handleSubscribeResponse(packet)
	case "MESSAGE":
		if control, ok := synthesizeControlAckFromSIPResponse(packet); ok {
			p.service.completeTunnelTransaction(strings.TrimSpace(control.RequestID), &control)
			p.service.deliverResponse(control)
			return nil, nil
		}
		if control, ok := p.service.synthesizeInlineAckFromCorrelation(packet); ok {
			p.service.completeTunnelTransaction(strings.TrimSpace(control.RequestID), &control)
			p.service.deliverResponse(control)
		}
	}
	return nil, nil
}

func (p *PacketProcessor) handleRegister(packet *transport.Packet, meta gb28181profile.Meta) {
	deviceID := firstNonEmpty(
		extractSIPUser(packet.Header("From")),
		extractSIPUser(packet.Header("Contact")),
		meta.DeviceID,
		extractSIPUser(meta.RequestURI),
		extractSIPUser(packet.Header("To")),
	)
	callbackAddr := normalizeSIPCallbackAddr(packet.Header("Contact"), packet.PeerAddr)
	transportName := firstNonEmpty(packet.Transport, "udp")
	expires, explicitUnregister := parseRegisterExpires(packet.Header("Expires"))
	if explicitUnregister {
		p.service.UnregisterPeer(deviceID)
		transport.LogBusinessEvent(p.logger, "unregister_received", "device_id", deviceID)
		p.logger.Info("gb28181 unregister handled", "device_id", deviceID)
		return
	}
	p.service.HandleRegister(deviceID, packet.PeerAddr, callbackAddr, transportName, expires)
	transport.LogBusinessEvent(p.logger, "register_received", "device_id", deviceID, "peer", packet.PeerAddr, "callback_addr", callbackAddr, "transport", transportName)
	p.logger.Info("gb28181 register handled", "device_id", deviceID, "peer", packet.PeerAddr, "callback_addr", callbackAddr, "transport", transportName)
}

func (p *PacketProcessor) handleKeepalive(packet *transport.Packet) error {
	item, err := gb28181profile.ParseKeepalive(packet.Payload)
	if err != nil {
		return fmt.Errorf("parse keepalive: %w", err)
	}
	p.service.HandleKeepalive(item.DeviceID, item.Status)
	transport.LogBusinessEvent(p.logger, "keepalive_received", "device_id", item.DeviceID, "status", item.Status)
	return nil
}

func (p *PacketProcessor) handleCatalog(packet *transport.Packet) error {
	item, err := gb28181profile.ParseCatalog(packet.Payload)
	if err != nil {
		return fmt.Errorf("parse catalog notify: %w", err)
	}
	peerDeviceID := firstNonEmpty(strings.TrimSpace(item.DeviceID), extractSIPUser(packet.Header("From")), p.inferConfiguredPeerDeviceID(packet))
	for _, device := range item.DeviceList {
		deviceID := firstNonEmpty(strings.TrimSpace(device.DeviceID), peerDeviceID)
		p.service.UpdatePeerCapabilities(deviceID, device)
		p.service.UpsertRemoteCatalogResource(peerDeviceID, device)
		transport.LogBusinessEvent(p.logger, "catalog_notify_received", "device_id", deviceID, "peer_device_id", peerDeviceID)
	}
	return nil
}

func (p *PacketProcessor) handleCatalogQuery(packet *transport.Packet) error {
	_, err := gb28181profile.ParseCatalogQuery(packet.Payload)
	if err != nil {
		return fmt.Errorf("parse catalog query: %w", err)
	}
	return nil
}

func (p *PacketProcessor) handleSubscribe(packet *transport.Packet) ([]*transport.Packet, error) {
	if p == nil || p.service == nil {
		return nil, nil
	}
	deviceID := firstNonEmpty(extractSIPUser(packet.Header("From")), extractSIPUser(packet.Header("To")), transport.AttrString(packet.Attrs, transport.AttrRequestURI))
	expires, _ := parseRegisterExpires(packet.Header("Expires"))
	local := p.service.LocalNode()
	dialog := DialogState{
		CallID:         packet.Header("Call-ID"),
		LocalURI:       stripSIPHeaderTag(packet.Header("To")),
		RemoteURI:      stripSIPHeaderTag(packet.Header("From")),
		ContactURI:     packet.Header("Contact"),
		LocalTag:       firstNonEmpty(extractSIPTag(packet.Header("To")), strings.TrimSpace(local.PreferredTag), "notify"),
		RemoteTag:      extractSIPTag(packet.Header("From")),
		RemoteTarget:   normalizeSIPContactURI(packet.Header("Contact"), extractSIPUser(packet.Header("From")), packet.PeerAddr),
		Transport:      firstNonEmpty(packet.Transport, "udp"),
		SubscriptionID: deviceID,
		NextLocalCSeq:  1,
	}
	p.service.BeginCatalogSubscription(deviceID, dialog, expires)
	peer, ok := p.service.FindPeer(deviceID)
	if !ok {
		return nil, nil
	}
	devices := p.service.SnapshotLocalCatalog()
	return p.service.BuildCatalogNotifyPackets(peer, devices)
}

func (p *PacketProcessor) handleRegisterResponse(packet *transport.Packet) {
	if p == nil || p.service == nil {
		return
	}
	deviceID := p.resolveResponsePeerDeviceID(packet)
	if deviceID == "" {
		deviceID = extractSIPUser(packet.Header("To"))
	}
	expires, _ := parseRegisterExpires(packet.Header("Expires"))
	if expires <= 0 {
		expires = p.service.Config().RegisterExpires
	}
	callbackAddr := normalizeSIPCallbackAddr(packet.Header("Contact"), packet.PeerAddr)
	transportName := firstNonEmpty(packet.Transport, "udp")
	p.service.AcknowledgeRegister(deviceID, packet.PeerAddr, callbackAddr, transportName, expires)
	p.logger.Info("gb28181 register response handled", "device_id", deviceID, "peer", packet.PeerAddr, "callback_addr", callbackAddr, "transport", transportName)
}

func (p *PacketProcessor) handleSubscribeResponse(packet *transport.Packet) {
	if p == nil || p.service == nil {
		return
	}
	deviceID := p.resolveResponsePeerDeviceID(packet)
	if deviceID == "" {
		deviceID = extractSIPUser(packet.Header("To"))
	}
	expires, _ := parseRegisterExpires(packet.Header("Expires"))
	if expires <= 0 {
		expires = p.service.Config().SubscriptionTTL
	}
	p.service.MarkCatalogSubscriptionRequested(deviceID, expires)
	transport.LogBusinessEvent(p.logger, "subscribe_response_received", "device_id", deviceID, "expires", expires)
	p.logger.Info("gb28181 subscribe response handled", "device_id", deviceID, "peer", packet.PeerAddr, "expires", expires)
}

func (p *PacketProcessor) decorateSuccessResponse(request, response *transport.Packet) {
	if p == nil || p.service == nil || request == nil || response == nil {
		return
	}
	local := p.service.LocalNode()
	method := methodFromCSeq(request.Header("CSeq"))
	if method == "" {
		method = transport.AttrString(request.Attrs, transport.AttrMethod)
	}
	user := firstNonEmptyString(strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID), "gateway")
	ensureResponseToTag(response)
	response.Headers["Date"] = []string{time.Now().UTC().Format(time.RFC1123)}
	response.Headers["Allow"] = []string{"REGISTER, MESSAGE, SUBSCRIBE, NOTIFY, INVITE, ACK, BYE"}
	response.Headers["Server"] = []string{serverHeader(local)}
	if reqID := strings.TrimSpace(getControlHeader(request, controlRequestIDHeader, legacyControlRequestIDHeader)); reqID != "" {
		setControlHeader(response, controlRequestIDHeader, legacyControlRequestIDHeader, reqID)
	}
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "REGISTER":
		expires, _ := parseRegisterExpires(request.Header("Expires"))
		if expires <= 0 {
			expires = p.service.Config().RegisterExpires
		}
		response.Headers["Expires"] = []string{itoa(int(expires / time.Second))}
		response.Headers["Contact"] = []string{localContactURI(local, user)}
	case "SUBSCRIBE":
		expires, _ := parseRegisterExpires(request.Header("Expires"))
		if expires <= 0 {
			expires = p.service.Config().SubscriptionTTL
		}
		response.Headers["Expires"] = []string{itoa(int(expires / time.Second))}
		if event := strings.TrimSpace(request.Header("Event")); event != "" {
			response.Headers["Event"] = []string{event}
		}
		response.Headers["Contact"] = []string{localContactURI(local, user)}
		response.Headers["Allow-Events"] = []string{"Catalog"}
	}
}

func (p *PacketProcessor) inferConfiguredPeerDeviceID(packet *transport.Packet) string {
	if p == nil || p.service == nil || packet == nil {
		return ""
	}
	if peer, ok := p.service.ResolveConfiguredPeerByAddr(packet.PeerAddr); ok {
		return strings.TrimSpace(peer.DeviceID)
	}
	return ""
}

func (p *PacketProcessor) resolveResponsePeerDeviceID(packet *transport.Packet) string {
	if p == nil || p.service == nil || packet == nil {
		return ""
	}
	local := p.service.LocalNode()
	localIDs := []string{strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID)}
	isLocal := func(v string) bool {
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return false
		}
		for _, candidate := range localIDs {
			if candidate != "" && strings.EqualFold(candidate, trimmed) {
				return true
			}
		}
		return false
	}
	configured := strings.TrimSpace(p.inferConfiguredPeerDeviceID(packet))
	if configured != "" && !isLocal(configured) {
		return configured
	}
	fromUser := extractSIPUser(packet.Header("From"))
	toUser := extractSIPUser(packet.Header("To"))
	for _, candidate := range []string{fromUser, toUser, configured} {
		if strings.TrimSpace(candidate) != "" && !isLocal(candidate) {
			return strings.TrimSpace(candidate)
		}
	}
	return firstNonEmpty(configured, fromUser, toUser)
}

func (p *PacketProcessor) handleControlPacket(ctx context.Context, packet *transport.Packet) ([]*transport.Packet, *gb28181profile.DeviceControl, error) {
	control, err := gb28181profile.ParseDeviceControl(packet.Payload)
	if err != nil {
		if fallback, ok := inferCompactControlRequest(packet); ok {
			control = fallback
		} else {
			return nil, nil, fmt.Errorf("parse device control: %w", err)
		}
	}
	mergeCompactControlRequestHeaders(packet, &control)
	mergePromotedTransferHeaders(packet, &control)
	if strings.TrimSpace(control.TunnelStage) == TunnelStageRequestIntentNotify {
		peerDeviceID := firstNonEmpty(strings.TrimSpace(control.DeviceID), extractSIPUser(packet.Header("From")), p.inferConfiguredPeerDeviceID(packet))
		intent := p.service.UpsertReverseProxyIntent(ReverseProxyIntent{IntentID: strings.TrimSpace(control.IntentID), PeerDeviceID: peerDeviceID, ResourceCode: firstNonEmpty(strings.TrimSpace(control.RelatedCode), strings.TrimSpace(control.DeviceID)), RequestID: strings.TrimSpace(control.RequestID), Method: strings.TrimSpace(control.Method), RequestPath: strings.TrimSpace(control.RequestPath), PendingWindow: control.PendingWindowMS})
		transport.LogBusinessEvent(p.logger, "reverse_proxy_intent_received", "peer_device_id", peerDeviceID, "resource_code", strings.TrimSpace(control.RelatedCode), "request_id", strings.TrimSpace(control.RequestID))
		if p.sender != nil {
			if err := p.service.TriggerReverseIntentInvite(ctx, p.sender, intent); err != nil && p.logger != nil {
				p.logger.Warn("gb28181 reverse invite trigger failed", "intent_id", intent.IntentID, "peer_device_id", peerDeviceID, "error", err)
			}
		}
		return nil, nil, nil
	}
	if strings.TrimSpace(control.TunnelStage) == TunnelStageRequestIntentPull {
		controls, ok := p.service.PullPendingReverseRequest(strings.TrimSpace(control.IntentID), strings.TrimSpace(control.RequestID))
		if !ok {
			return nil, nil, nil
		}
		p.service.MarkReverseProxyIntentPulled(strings.TrimSpace(control.IntentID), strings.TrimSpace(control.RequestID))
		packets, buildErr := p.buildTunnelPackets(packet, "", controls)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		transport.LogBusinessEvent(p.logger, "reverse_proxy_pull_served", "intent_id", strings.TrimSpace(control.IntentID), "request_id", strings.TrimSpace(control.RequestID), "controls", len(controls))
		return packets, nil, nil
	}
	if cached := p.handleCachedReplay(packet, control); len(cached) > 0 {
		return cached, nil, nil
	}
	callID := firstNonEmpty(packet.Header("Call-ID"), transport.AttrString(packet.Attrs, transport.AttrSessionID), packet.SessionID)
	merged, done, err := p.service.HandleInboundControl(callID, control)
	if err != nil {
		return nil, nil, fmt.Errorf("handle inbound control: %w", err)
	}
	if done && isReverseResponseStage(merged) {
		p.service.RecordReverseProxyResult(merged)
	}
	if repairControls, ok := p.service.ConsumeRepairPlan(control.RequestID); ok {
		packets, buildErr := p.buildTunnelPackets(packet, control.DeviceID, repairControls)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return packets, nil, nil
	}
	if !done || !isRequestStage(merged.TunnelStage) || p.requestHandler == nil || p.sender == nil {
		return nil, nil, nil
	}
	transport.LogBusinessEvent(p.logger, "control_request_dispatch", "device_id", merged.DeviceID, "request_id", merged.RequestID, "tunnel_stage", merged.TunnelStage, "method", merged.Method, "path", merged.RequestPath, "raw_query", merged.RawQuery, "mode", classifyControlMode(packet))
	controls, err := p.requestHandler.HandleTunnelRequest(ctx, merged)
	if err != nil {
		if inlineErr, ok := p.buildControlOnlyInlineErrorAck(merged, err); ok {
			transport.LogBusinessEvent(p.logger, "control_request_failed", "device_id", merged.DeviceID, "request_id", merged.RequestID, "mode", classifyControlMode(packet), "delivery", "sip_response_ack", "error", err.Error())
			return nil, &inlineErr, nil
		}
		return nil, nil, err
	}
	controls = normalizeControlOnlyTransferResponses(merged, controls)
	if isControlOnlyTransferStage(merged.TunnelStage) {
		// RequestTransferOpen/Close belongs to the session-control chain. It must
		// finish on the original SIP transaction instead of forking a second tx-* leg.
		if inlineAck, _, ok := extractInlineSIPAckControl(merged, controls); ok {
			transport.LogBusinessEvent(p.logger, "control_request_completed", "device_id", merged.DeviceID, "request_id", merged.RequestID, "mode", classifyControlMode(packet), "delivery", "sip_response_ack", "response_scope", "single_transaction")
			return nil, &inlineAck, nil
		}
		return nil, nil, fmt.Errorf("control-only transfer stage must complete on inline SIP ack request_id=%s stage=%s", strings.TrimSpace(merged.RequestID), strings.TrimSpace(merged.TunnelStage))
	}
	if inlineAck, remaining, ok := extractInlineSIPAckControl(merged, controls); ok {
		delivery := "sip_response_ack"
		if len(remaining) > 0 {
			delivery = "sip_response_ack+tunnel_response"
		}
		transport.LogBusinessEvent(p.logger, "control_request_completed", "device_id", merged.DeviceID, "request_id", merged.RequestID, "mode", classifyControlMode(packet), "delivery", delivery)
		var packets []*transport.Packet
		if len(remaining) > 0 {
			p.service.StoreResponsePlan(merged.RequestID, remaining)
			if isReverseResourceRequest(merged) {
				p.service.MarkReverseProxyIntentResponseReady(strings.TrimSpace(merged.IntentID), strings.TrimSpace(merged.RequestID))
			}
			var buildErr error
			packets, buildErr = p.buildTunnelPackets(packet, merged.DeviceID, remaining)
			if buildErr != nil {
				if inlineErr, ok := p.buildControlOnlyInlineErrorAck(merged, buildErr); ok {
					transport.LogBusinessEvent(p.logger, "control_request_failed", "device_id", merged.DeviceID, "request_id", merged.RequestID, "mode", classifyControlMode(packet), "delivery", "sip_response_ack", "error", buildErr.Error())
					return nil, &inlineErr, nil
				}
				return nil, nil, buildErr
			}
		}
		return packets, &inlineAck, nil
	}
	p.service.StoreResponsePlan(merged.RequestID, controls)
	if isReverseResourceRequest(merged) {
		p.service.MarkReverseProxyIntentResponseReady(strings.TrimSpace(merged.IntentID), strings.TrimSpace(merged.RequestID))
	}
	transport.LogBusinessEvent(p.logger, "control_request_completed", "device_id", merged.DeviceID, "request_id", merged.RequestID, "mode", classifyControlMode(packet))
	packets, buildErr := p.buildTunnelPackets(packet, merged.DeviceID, controls)
	if buildErr != nil {
		if inlineErr, ok := p.buildControlOnlyInlineErrorAck(merged, buildErr); ok {
			transport.LogBusinessEvent(p.logger, "control_request_failed", "device_id", merged.DeviceID, "request_id", merged.RequestID, "mode", classifyControlMode(packet), "delivery", "sip_response_ack", "error", buildErr.Error())
			return nil, &inlineErr, nil
		}
		return nil, nil, buildErr
	}
	return packets, nil, nil
}

func isReverseResourceRequest(control gb28181profile.DeviceControl) bool {
	related := strings.TrimSpace(control.RelatedCode)
	return strings.TrimSpace(control.IntentID) != "" && strings.HasPrefix(related, "resource.")
}

func isReverseResponseStage(control gb28181profile.DeviceControl) bool {
	if strings.TrimSpace(control.IntentID) == "" {
		return false
	}
	stage := strings.TrimSpace(control.TunnelStage)
	return stage == TunnelStageResponseEnd || strings.HasPrefix(stage, "Response")
}

func (p *PacketProcessor) handleCachedReplay(packet *transport.Packet, control gb28181profile.DeviceControl) []*transport.Packet {
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return nil
	}
	controls, ok := p.service.FindResponsePlan(requestID)
	if !ok {
		return nil
	}
	stage := strings.TrimSpace(control.TunnelStage)
	replay := selectCachedReplayControls(controls, control)
	replay = p.service.limitReplayControls(requestID, replay)
	if len(replay) == 0 || !shouldReplayCachedResponse(stage) {
		return nil
	}
	if isRepairHintStage(stage) {
		missing := parseRepairHint(control)
		p.service.markTunnelTransactionRepairResend(requestID, missing)
		if p.service.reliability != nil {
			p.service.reliability.observeRepairResend(countReplayChunks(replay))
		}
	}
	packets, err := p.buildTunnelPackets(packet, control.DeviceID, replay)
	if err != nil {
		p.logger.Warn("gb28181 replay cached response failed", "request_id", requestID, "stage", stage, "error", err)
		return nil
	}
	p.logger.Info("gb28181 replay cached tunnel response", "request_id", requestID, "stage", stage, "replay_controls", len(replay))
	return packets
}

func selectCachedReplayControls(controls []gb28181profile.DeviceControl, hint gb28181profile.DeviceControl) []gb28181profile.DeviceControl {
	stage := strings.TrimSpace(hint.TunnelStage)
	if !shouldReplayCachedResponse(stage) {
		return nil
	}
	if stage != TunnelStageResponseRepairHint {
		out := make([]gb28181profile.DeviceControl, len(controls))
		copy(out, controls)
		return out
	}
	missing := normalizeChunkIndexes(parseRepairHint(hint))
	if len(missing) == 0 {
		out := make([]gb28181profile.DeviceControl, len(controls))
		copy(out, controls)
		return out
	}
	missingSet := map[int]struct{}{}
	for _, idx := range missing {
		missingSet[idx] = struct{}{}
	}
	out := make([]gb28181profile.DeviceControl, 0, len(missing)+1)
	for _, control := range controls {
		switch strings.TrimSpace(control.TunnelStage) {
		case TunnelStageResponseChunk:
			if _, ok := missingSet[control.ChunkIndex]; ok {
				out = append(out, control)
			}
		case TunnelStageResponseEnd:
			out = append(out, control)
		case "", TunnelStageResponseStart:
			if len(missingSet) == 0 {
				out = append(out, control)
			}
		}
	}
	if len(out) == 0 {
		out = make([]gb28181profile.DeviceControl, len(controls))
		copy(out, controls)
	}
	return out
}

func countReplayChunks(controls []gb28181profile.DeviceControl) int {
	count := 0
	for _, control := range controls {
		if strings.TrimSpace(control.TunnelStage) == TunnelStageResponseChunk || strings.TrimSpace(control.TunnelStage) == TunnelStageRequestFragmentChunk {
			count++
		}
	}
	if count == 0 && len(controls) > 0 {
		return len(controls)
	}
	return count
}

func (p *PacketProcessor) buildTunnelPackets(packet *transport.Packet, deviceID string, controls []gb28181profile.DeviceControl) ([]*transport.Packet, error) {
	if len(controls) == 0 {
		return nil, nil
	}
	for _, control := range controls {
		if isCompactTransferManagementResponse(control) {
			return nil, &tunnelReplyBuildError{err: fmt.Errorf("control-only transfer response must stay inline and cannot fork explicit tunnel packet request_id=%s", strings.TrimSpace(control.RequestID))}
		}
	}
	peer, ok := p.resolveTunnelReplyPeer(packet, deviceID)
	if !ok {
		return nil, &tunnelReplyBuildError{err: fmt.Errorf("gb28181 peer is not available for device=%s", deviceID)}
	}
	packets := make([]*transport.Packet, 0, len(controls))
	for _, control := range controls {
		responsePacket, err := p.service.BuildTunnelPacket(peer, control)
		if err != nil {
			return nil, &tunnelReplyBuildError{err: err}
		}
		packets = append(packets, responsePacket)
	}
	return packets, nil
}

func (p *PacketProcessor) resolveTunnelReplyPeer(packet *transport.Packet, deviceID string) (PeerState, bool) {
	if p == nil || p.service == nil || packet == nil {
		return PeerState{}, false
	}
	resolvedDeviceID := firstNonEmpty(strings.TrimSpace(deviceID), extractSIPUser(packet.Header("From")), p.inferConfiguredPeerDeviceID(packet), extractSIPUser(packet.Header("To")))
	if peer, ok := p.service.FindPeer(resolvedDeviceID); ok {
		return peer, true
	}
	peer := PeerState{
		DeviceID:     strings.TrimSpace(resolvedDeviceID),
		RemoteAddr:   strings.TrimSpace(packet.PeerAddr),
		CallbackAddr: normalizeSIPCallbackAddr(packet.Header("Contact"), packet.PeerAddr),
		Transport:    firstNonEmpty(strings.TrimSpace(packet.Transport), "udp"),
	}
	if configured, ok := p.service.ResolveConfiguredPeerByDeviceOrAddr(resolvedDeviceID, packet.PeerAddr); ok {
		peer.DeviceID = firstNonEmpty(strings.TrimSpace(peer.DeviceID), strings.TrimSpace(configured.DeviceID), strings.TrimSpace(configured.NodeID))
		peer.Transport = firstNonEmpty(strings.TrimSpace(peer.Transport), strings.TrimSpace(configured.Transport), "udp")
		peer.RemoteAddr = firstNonEmpty(strings.TrimSpace(packet.PeerAddr), strings.TrimSpace(configured.RemoteAddr), strings.TrimSpace(configured.CallbackAddr))
		peer.CallbackAddr = firstNonEmpty(strings.TrimSpace(peer.CallbackAddr), strings.TrimSpace(configured.CallbackAddr), strings.TrimSpace(configured.RemoteAddr), strings.TrimSpace(packet.PeerAddr))
	}
	if strings.TrimSpace(peer.DeviceID) == "" {
		peer.DeviceID = firstNonEmpty(extractSIPUser(packet.Header("From")), extractSIPUser(packet.Header("To")))
	}
	if strings.TrimSpace(peer.RemoteAddr) == "" && strings.TrimSpace(peer.CallbackAddr) != "" {
		peer.RemoteAddr = strings.TrimSpace(peer.CallbackAddr)
	}
	if strings.TrimSpace(peer.CallbackAddr) == "" && strings.TrimSpace(peer.RemoteAddr) != "" {
		peer.CallbackAddr = strings.TrimSpace(peer.RemoteAddr)
	}
	if strings.TrimSpace(peer.DeviceID) == "" || (strings.TrimSpace(peer.RemoteAddr) == "" && strings.TrimSpace(peer.CallbackAddr) == "") {
		return PeerState{}, false
	}
	return peer, true
}

func (p *PacketProcessor) buildRegisterChallengeResponse(packet *transport.Packet, meta gb28181profile.Meta) (*transport.Packet, bool) {
	if p == nil || p.service == nil || packet == nil {
		return nil, false
	}
	deviceID := firstNonEmpty(extractSIPUser(packet.Header("From")), meta.DeviceID, extractSIPUser(packet.Header("To")))
	peer, ok := p.service.ResolveConfiguredPeerByDeviceOrAddr(deviceID, packet.PeerAddr)
	if !ok || strings.TrimSpace(peer.RegisterAuthPassword) == "" || strings.TrimSpace(packet.Header("Authorization")) != "" {
		return nil, false
	}
	response, err := transport.BuildSIPResponsePacket(packet, 401, "Unauthorized")
	if err != nil {
		return nil, false
	}
	local := p.service.LocalNode()
	realm := firstNonEmptyString(strings.TrimSpace(peer.RegisterAuthRealm), strings.TrimSpace(local.RegisterAuthRealm), strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID), "httpoversip")
	response.Headers["WWW-Authenticate"] = []string{buildDigestChallengeHeader(realm)}
	p.decorateSuccessResponse(packet, response)
	transport.LogBusinessEvent(p.logger, "register_challenged", "device_id", deviceID, "peer", packet.PeerAddr, "realm", realm)
	return response, true
}

func (p *PacketProcessor) handleRegisterChallengeResponse(ctx context.Context, packet *transport.Packet) error {
	if p == nil || p.service == nil || p.sender == nil || packet == nil {
		return nil
	}
	challenge := parseRegisterDigestChallenge(packet.Header("WWW-Authenticate"))
	if strings.TrimSpace(challenge.Nonce) == "" {
		return nil
	}
	deviceID := p.inferConfiguredPeerDeviceID(packet)
	if deviceID == "" {
		deviceID = extractSIPUser(packet.Header("To"))
	}
	peer, ok := p.service.ResolveConfiguredPeerByDeviceOrAddr(deviceID, packet.PeerAddr)
	if !ok {
		return nil
	}
	peer.RegisterChallenge = challenge
	p.service.RememberRegisterChallenge(deviceID, challenge)
	registerPacket, err := p.service.BuildRegisterPacket(peer, p.service.Config().RegisterExpires)
	if err != nil {
		return err
	}
	callID := firstNonEmpty(packet.Header("Call-ID"), fmt.Sprintf("register-%d", time.Now().UTC().UnixNano()))
	registerPacket.Headers["Call-ID"] = []string{callID}
	registerPacket.Headers["CSeq"] = []string{incrementRegisterCSeq(packet.Header("CSeq"))}
	if auth := buildRegisterAuthorization(peer, "REGISTER", buildRegistrarRequestURI(peer), parseCSeqNumber(registerPacket.Header("CSeq"))); auth != "" {
		registerPacket.Headers["Authorization"] = []string{auth}
	} else {
		transport.LogBusinessEvent(p.logger, "register_challenge_missing_credentials", "device_id", deviceID, "peer", packet.PeerAddr, "realm", challenge.Realm, "username", strings.TrimSpace(peer.RegisterAuthUsername), "has_password", strings.TrimSpace(peer.RegisterAuthPassword) != "")
	}
	transport.LogBusinessEvent(p.logger, "register_challenge_received", "device_id", deviceID, "peer", packet.PeerAddr)
	return p.sender.EnqueueSend(ctx, registerPacket)
}

func isTransferManagementRequestStage(stage string) bool {
	switch strings.TrimSpace(stage) {
	case "RequestTransferOpen", "RequestTransferClose", "RequestUploadTransferOpen", "RequestUploadTransferChunk", "RequestUploadTransferClose":
		return true
	default:
		return false
	}
}

func isControlOnlyTransferStage(stage string) bool {
	switch strings.TrimSpace(stage) {
	case "RequestTransferOpen", "RequestTransferClose", "RequestUploadTransferOpen", "RequestUploadTransferClose":
		return true
	default:
		return false
	}
}

func normalizeControlOnlyTransferResponses(request gb28181profile.DeviceControl, controls []gb28181profile.DeviceControl) []gb28181profile.DeviceControl {
	if !isControlOnlyTransferStage(request.TunnelStage) || len(controls) == 0 {
		return controls
	}
	normalized := make([]gb28181profile.DeviceControl, 0, len(controls))
	for _, control := range controls {
		stage := strings.TrimSpace(control.TunnelStage)
		if stage == TunnelStageResponseEnd || stage == TunnelStageResponseStart {
			control.BodyBase64 = ""
			control.BodyContentType = ""
			control.ContentLength = 0
			control.BodyLength = 0
		}
		normalized = append(normalized, control)
	}
	return normalized
}

func (p *PacketProcessor) buildControlOnlyInlineErrorAck(request gb28181profile.DeviceControl, err error) (gb28181profile.DeviceControl, bool) {
	if !isControlOnlyTransferStage(request.TunnelStage) {
		return gb28181profile.DeviceControl{}, false
	}
	reason := strings.TrimSpace(err.Error())
	if reason == "" {
		reason = "control request failed"
	}
	if len(reason) > 160 {
		reason = reason[:160]
	}
	return gb28181profile.DeviceControl{
		CmdType:      "DeviceControl",
		TunnelStage:  TunnelStageResponseEnd,
		RequestID:    strings.TrimSpace(request.RequestID),
		IntentID:     strings.TrimSpace(request.IntentID),
		RelatedCode:  strings.TrimSpace(request.RelatedCode),
		DeviceID:     strings.TrimSpace(request.DeviceID),
		StatusCode:   503,
		Reason:       reason,
		ResponseMode: "inline",
	}, true
}

func extractInlineSIPAckControl(request gb28181profile.DeviceControl, controls []gb28181profile.DeviceControl) (gb28181profile.DeviceControl, []gb28181profile.DeviceControl, bool) {
	if !isTransferManagementRequestStage(request.TunnelStage) || len(controls) == 0 {
		return gb28181profile.DeviceControl{}, controls, false
	}
	if isControlOnlyTransferStage(request.TunnelStage) {
		for _, control := range controls {
			if !isInlineSIPAckEligible(control) {
				continue
			}
			stage := strings.TrimSpace(control.TunnelStage)
			if stage != TunnelStageResponseEnd && stage != TunnelStageResponseStart {
				continue
			}
			return control, nil, true
		}
		return gb28181profile.DeviceControl{}, controls, false
	}
	if len(controls) != 1 {
		return gb28181profile.DeviceControl{}, controls, false
	}
	control := controls[0]
	if !isInlineSIPAckEligible(control) {
		return gb28181profile.DeviceControl{}, controls, false
	}
	return control, nil, true
}

func isInlineSIPAckEligible(control gb28181profile.DeviceControl) bool {
	stage := strings.TrimSpace(control.TunnelStage)
	if stage != TunnelStageResponseEnd && stage != TunnelStageResponseStart {
		return false
	}
	if strings.TrimSpace(control.BodyBase64) != "" || control.BodyLength > 0 || control.ContentLength > 0 {
		return false
	}
	return true
}

func decorateControlAckResponse(packet *transport.Packet, control gb28181profile.DeviceControl) {
	if packet == nil {
		return
	}
	packet.EnsureInitialized()
	setControlHeader(packet, controlStageHeader, legacyControlStageHeader, control.TunnelStage)
	setControlHeader(packet, controlRequestIDHeader, legacyControlRequestIDHeader, control.RequestID)
	setControlHeader(packet, controlAckMarkerHeader, legacyControlAckMarkerHeader, "1")
	statusCode := control.StatusCode
	if statusCode <= 0 {
		statusCode = 200
	}
	setControlHeader(packet, controlStatusCodeHeader, legacyControlStatusCodeHeader, strconv.Itoa(statusCode))
	if strings.TrimSpace(control.Reason) != "" {
		setControlHeader(packet, controlReasonHeader, legacyControlReasonHeader, control.Reason)
	}
	for _, header := range control.Headers {
		key := strings.TrimSpace(header.Key)
		value := strings.TrimSpace(header.Value)
		if key == "" || value == "" || !isPromotedTransferHeader(key) {
			continue
		}
		packet.Headers[key] = []string{value}
	}
}

func synthesizeControlAckFromSIPResponse(packet *transport.Packet) (gb28181profile.DeviceControl, bool) {
	if packet == nil {
		return gb28181profile.DeviceControl{}, false
	}
	ackMarker := strings.ToLower(strings.TrimSpace(getControlHeader(packet, controlAckMarkerHeader, legacyControlAckMarkerHeader)))
	if ackMarker != "1" && ackMarker != "true" && ackMarker != "yes" && ackMarker != "ack" {
		return gb28181profile.DeviceControl{}, false
	}
	stage := strings.TrimSpace(getControlHeader(packet, controlStageHeader, legacyControlStageHeader))
	requestID := strings.TrimSpace(getControlHeader(packet, controlRequestIDHeader, legacyControlRequestIDHeader))
	if stage == "" || requestID == "" {
		return gb28181profile.DeviceControl{}, false
	}
	statusCode, _ := strconv.Atoi(strings.TrimSpace(getControlHeader(packet, controlStatusCodeHeader, legacyControlStatusCodeHeader)))
	if statusCode <= 0 {
		statusCode = transport.AttrInt(packet.Attrs, transport.AttrStatusCode, 200)
	}
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: stage, RequestID: requestID, StatusCode: statusCode, Reason: strings.TrimSpace(getControlHeader(packet, controlReasonHeader, legacyControlReasonHeader))}
	mergePromotedTransferHeaders(packet, &control)
	return control, true
}

func classifyControlMode(packet *transport.Packet) string {
	if strings.EqualFold(methodFromCSeq(packet.Header("CSeq")), "INVITE") {
		return "invite_control"
	}
	return "message_control"
}

func incrementRegisterCSeq(raw string) string {
	return fmt.Sprintf("%d REGISTER", parseCSeqNumber(raw)+1)
}
func parseCSeqNumber(raw string) int {
	parts := strings.Fields(strings.TrimSpace(raw))
	if len(parts) == 0 {
		return 1
	}
	value, err := strconv.Atoi(parts[0])
	if err != nil || value <= 0 {
		return 1
	}
	return value
}

func packetMeta(packet *transport.Packet) gb28181profile.Meta {
	if packet == nil {
		return gb28181profile.Meta{}
	}
	if meta, ok := packet.Attrs[transport.AttrGB28181].(gb28181profile.Meta); ok {
		return meta
	}
	return gb28181profile.Meta{MessageType: transport.AttrString(packet.Attrs, transport.AttrMessageType), Method: transport.AttrString(packet.Attrs, transport.AttrMethod), RequestURI: transport.AttrString(packet.Attrs, transport.AttrRequestURI), StatusCode: transport.AttrInt(packet.Attrs, transport.AttrStatusCode, 0)}
}

func inferDeviceControlFallback(packet *transport.Packet, meta gb28181profile.Meta) bool {
	if packet == nil {
		return false
	}
	method := strings.ToUpper(strings.TrimSpace(firstNonEmpty(strings.TrimSpace(meta.Method), transport.AttrString(packet.Attrs, transport.AttrMethod), methodFromCSeq(packet.Header("CSeq")))))
	if method != "MESSAGE" && method != "INVITE" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(meta.CmdType), "DeviceControl") || strings.TrimSpace(meta.TunnelStage) != "" || strings.TrimSpace(meta.RequestID) != "" {
		return true
	}
	if inferTransferManagementStage(packet) != "" {
		return true
	}
	payload := packet.Payload
	if len(payload) == 0 {
		return false
	}
	trimmed := strings.ToLower(strings.TrimSpace(string(payload)))
	if !strings.Contains(trimmed, "<control") {
		return false
	}
	control, err := gb28181profile.ParseDeviceControl(payload)
	if err != nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(control.CmdType), "DeviceControl") {
		return true
	}
	return strings.TrimSpace(control.TunnelStage) != "" || strings.TrimSpace(control.RequestID) != ""
}

func trimPreview(payload []byte, limit int) string {
	if limit <= 0 {
		limit = 160
	}
	trimmed := strings.TrimSpace(string(payload))
	if len(trimmed) <= limit {
		return trimmed
	}
	return trimmed[:limit] + "..."
}

func looksLikeGB28181SignalPacket(packet *transport.Packet) bool {
	if packet == nil || packet.Protocol != transport.ProtocolSIP {
		return false
	}
	method := strings.ToUpper(strings.TrimSpace(firstNonEmpty(
		transport.AttrString(packet.Attrs, transport.AttrMethod),
		methodFromCSeq(packet.Header("CSeq")),
	)))
	if method == "" {
		return false
	}
	switch method {
	case "REGISTER", "MESSAGE", "SUBSCRIBE", "NOTIFY", "INVITE", "ACK", "BYE":
	default:
		return false
	}
	for _, candidate := range []string{
		transport.AttrString(packet.Attrs, transport.AttrRequestURI),
		packet.Header("From"),
		packet.Header("To"),
		packet.Header("Contact"),
	} {
		if looksLikeGB28181DeviceID(extractSIPUser(candidate)) {
			return true
		}
	}
	return false
}

func methodFromCSeq(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parts := strings.Fields(trimmed)
	if len(parts) < 2 {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(parts[1]))
}

func isDigitsOnly(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	for _, r := range trimmed {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func looksLikeGB28181DeviceID(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	if len(trimmed) < 8 || len(trimmed) > 32 {
		return false
	}
	for _, r := range trimmed {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func shouldReplayCachedResponse(stage string) bool {
	trimmed := strings.TrimSpace(stage)
	if trimmed == "" {
		return true
	}
	switch trimmed {
	case TunnelStageRequest, TunnelStageRequestFragmentCommit, TunnelStageResponseRepairHint:
		return true
	default:
		return false
	}
}

func isRequestStage(stage string) bool {
	trimmed := strings.TrimSpace(stage)
	return trimmed == "" || trimmed == TunnelStageRequest || strings.HasPrefix(trimmed, "Request")
}

func normalizeSIPCallbackAddr(raw string, fallback string) string {
	if hostPort, ok := extractSIPHostPort(raw); ok {
		return hostPort
	}
	return strings.TrimSpace(fallback)
}

func extractSIPHostPort(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	trimmed = strings.Trim(trimmed, "<>\"'")
	if idx := strings.Index(strings.ToLower(trimmed), "sip:"); idx >= 0 {
		trimmed = trimmed[idx+4:]
	}
	if idx := strings.Index(trimmed, ";"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if idx := strings.Index(trimmed, ">"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if idx := strings.Index(trimmed, "@"); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" {
		return "", false
	}
	idx := strings.LastIndex(trimmed, ":")
	if idx <= 0 || idx >= len(trimmed)-1 {
		return "", false
	}
	host := strings.TrimSpace(strings.Trim(trimmed[:idx], "[]"))
	port := strings.TrimSpace(trimmed[idx+1:])
	if host == "" || !isDigitsOnly(port) {
		return "", false
	}
	return fmt.Sprintf("%s:%s", host, port), true
}

func normalizeSIPContactURI(raw string, fallbackUser string, fallbackAddr string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		trimmed = strings.Trim(trimmed, "<>\"'")
		if idx := strings.Index(trimmed, ";"); idx >= 0 {
			trimmed = trimmed[:idx]
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "sip:") {
			return trimmed
		}
	}
	if hostPort, ok := extractSIPHostPort(raw); ok {
		user := firstNonEmpty(strings.TrimSpace(fallbackUser), "peer")
		return fmt.Sprintf("sip:%s@%s", user, hostPort)
	}
	trimmedFallback := strings.TrimSpace(fallbackAddr)
	if trimmedFallback != "" {
		user := firstNonEmpty(strings.TrimSpace(fallbackUser), "peer")
		return fmt.Sprintf("sip:%s@%s", user, trimmedFallback)
	}
	return ""
}

func extractSIPTag(raw string) string {
	lower := strings.ToLower(raw)
	idx := strings.Index(lower, ";tag=")
	if idx < 0 {
		return ""
	}
	value := raw[idx+5:]
	if cut := strings.IndexAny(value, ";> "); cut >= 0 {
		value = value[:cut]
	}
	return strings.TrimSpace(strings.Trim(value, "<>\"'"))
}

func stripSIPHeaderTag(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	idx := strings.Index(lower, ";tag=")
	if idx < 0 {
		return trimmed
	}
	return strings.TrimSpace(trimmed[:idx])
}

func ensureResponseToTag(packet *transport.Packet) {
	if packet == nil {
		return
	}
	values := packet.Headers["To"]
	if len(values) == 0 {
		return
	}
	current := strings.TrimSpace(values[0])
	if strings.Contains(strings.ToLower(current), ";tag=") {
		return
	}
	packet.Headers["To"] = []string{ensureTaggedURI(current, fmt.Sprintf("resp-%d", time.Now().UTC().UnixNano()))}
}

func parseRegisterExpires(raw string) (time.Duration, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	seconds, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, false
	}
	if seconds <= 0 {
		return 0, true
	}
	return time.Duration(seconds) * time.Second, false
}

func extractSIPUser(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	start := strings.Index(strings.ToLower(trimmed), "sip:")
	if start >= 0 {
		trimmed = trimmed[start+4:]
	}
	if idx := strings.IndexAny(trimmed, "@;> "); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return strings.TrimSpace(strings.Trim(trimmed, "<>\"'"))
}
