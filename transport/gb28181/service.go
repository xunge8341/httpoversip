package gb28181

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type Service struct {
	mu                   sync.RWMutex
	logger               *slog.Logger
	cfg                  ServiceConfig
	fragments            *FragmentStore
	planner              *FragmentPlanner
	adaptive             *adaptiveResilienceRuntime
	peers                map[string]*PeerState
	subscriptions        map[string]*CatalogSubscription
	observers            []Observer
	responseWaiters      map[string]chan gb28181profile.DeviceControl
	responsePlans        map[string]cachedResponsePlan
	repairPlans          map[string][]gb28181profile.DeviceControl
	reliability          *reliabilityRuntime
	localNode            LocalNode
	configuredPeers      map[string]ConfiguredPeer
	localCatalogProvider func() []gb28181profile.CatalogDevice
	pendingInvites       map[string]PendingInvite
	transactions         map[string]*TunnelTransaction
	remoteCatalog        map[string]RemoteCatalogResource
	reverseIntents       map[string]ReverseProxyIntent
	pendingReverse       map[string]PendingReverseRequest
	reverseResults       map[string]ReverseProxyResult
	pendingInlineAcks    map[string]pendingInlineAckExpectation
}

type pendingInlineAckExpectation struct {
	CallID    string
	RequestID string
	Stage     string
	AddedAt   time.Time
}

type cachedResponsePlan struct {
	Controls  []gb28181profile.DeviceControl
	UpdatedAt time.Time
}

func DefaultServiceConfig() ServiceConfig {
	return ServiceConfig{
		KeepaliveTTL:                90 * time.Second,
		SubscriptionTTL:             time.Hour,
		RegisterExpires:             time.Hour,
		RegisterRenewBefore:         5 * time.Minute,
		HeartbeatInterval:           15 * time.Second,
		RequestInitiator:            "invite",
		Fragmentation:               DefaultFragmentationConfig(),
		MaxResponseWaiters:          2048,
		MaxResponsePlans:            2048,
		RepairFeedbackEnabled:       true,
		RepairMaxHintsPerTxn:        3,
		RepairMaxReplayChunksPerTxn: 64,
		RepairMaxRoundsPerTxn:       6,
		RepairAdaptiveBudget:        true,
		RepairRoundBackoff:          2 * time.Second,
		ReverseRequestTTL:           2 * time.Minute,
		ReverseResultTTL:            10 * time.Minute,
		ReverseMaxPullsPerRequest:   3,
		AutoReverseInvite:           true,
		FECEnabled:                  false,
		FECDataShards:               8,
		FECParityShards:             2,
		AdaptiveWindow:              30 * time.Second,
		AdaptiveFragmentFloorBytes:  192,
	}
}

func NewService(cfg ServiceConfig, logger *slog.Logger) *Service {
	cfg = cfg.withDefaults()
	svc := &Service{
		logger:               ensureLogger(logger),
		cfg:                  cfg,
		fragments:            NewFragmentStore(cfg.Fragmentation.ReassemblyTTL).WithLimits(cfg.Fragmentation.MaxActiveRequests, cfg.Fragmentation.MaxFragmentBytes),
		planner:              NewFragmentPlanner(cfg.Fragmentation),
		adaptive:             newAdaptiveResilienceRuntime(cfg.AdaptiveWindow),
		peers:                map[string]*PeerState{},
		subscriptions:        map[string]*CatalogSubscription{},
		observers:            make([]Observer, 0, 2),
		responseWaiters:      map[string]chan gb28181profile.DeviceControl{},
		responsePlans:        map[string]cachedResponsePlan{},
		repairPlans:          map[string][]gb28181profile.DeviceControl{},
		reliability:          newReliabilityRuntime(),
		configuredPeers:      map[string]ConfiguredPeer{},
		pendingInvites:       map[string]PendingInvite{},
		transactions:         map[string]*TunnelTransaction{},
		remoteCatalog:        map[string]RemoteCatalogResource{},
		reverseIntents:       map[string]ReverseProxyIntent{},
		pendingReverse:       map[string]PendingReverseRequest{},
		reverseResults:       map[string]ReverseProxyResult{},
		pendingInlineAcks:    map[string]pendingInlineAckExpectation{},
		localCatalogProvider: func() []gb28181profile.CatalogDevice { return nil },
	}
	_ = svc.loadRuntimeState()
	return svc
}

func (s *Service) rememberInlineAckExpectation(callID string, control gb28181profile.DeviceControl) {
	if s == nil {
		return
	}
	callID = strings.TrimSpace(callID)
	requestID := strings.TrimSpace(control.RequestID)
	stage := strings.TrimSpace(control.TunnelStage)
	if callID == "" || requestID == "" || !isTransferManagementRequestStage(stage) || strings.HasPrefix(stage, "Response") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingInlineAcks == nil {
		s.pendingInlineAcks = map[string]pendingInlineAckExpectation{}
	}
	s.pendingInlineAcks[callID] = pendingInlineAckExpectation{CallID: callID, RequestID: requestID, Stage: stage, AddedAt: time.Now().UTC()}
}

func (s *Service) consumeInlineAckExpectation(callID string) (pendingInlineAckExpectation, bool) {
	if s == nil {
		return pendingInlineAckExpectation{}, false
	}
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return pendingInlineAckExpectation{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.pendingInlineAcks[callID]
	if !ok {
		return pendingInlineAckExpectation{}, false
	}
	delete(s.pendingInlineAcks, callID)
	return entry, true
}

func (s *Service) synthesizeInlineAckFromCorrelation(packet *transport.Packet) (gb28181profile.DeviceControl, bool) {
	if s == nil || packet == nil {
		return gb28181profile.DeviceControl{}, false
	}
	entry, ok := s.consumeInlineAckExpectation(strings.TrimSpace(packet.Header("Call-ID")))
	if !ok {
		return gb28181profile.DeviceControl{}, false
	}
	statusCode := transport.AttrInt(packet.Attrs, transport.AttrStatusCode, 200)
	if statusCode <= 0 {
		statusCode = 200
	}
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: entry.RequestID, StatusCode: statusCode, Reason: strings.TrimSpace(transport.AttrString(packet.Attrs, transport.AttrReason))}
	if control.Reason == "" {
		control.Reason = strings.TrimSpace(getControlHeader(packet, controlReasonHeader, legacyControlReasonHeader))
	}
	mergePromotedTransferHeaders(packet, &control)
	return control, true
}

func (cfg ServiceConfig) withDefaults() ServiceConfig {
	defaults := DefaultServiceConfig()
	if cfg.KeepaliveTTL <= 0 {
		cfg.KeepaliveTTL = defaults.KeepaliveTTL
	}
	if cfg.SubscriptionTTL <= 0 {
		cfg.SubscriptionTTL = defaults.SubscriptionTTL
	}
	if cfg.RegisterExpires <= 0 {
		cfg.RegisterExpires = defaults.RegisterExpires
	}
	if cfg.RegisterRenewBefore <= 0 {
		cfg.RegisterRenewBefore = defaults.RegisterRenewBefore
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = defaults.HeartbeatInterval
	}
	cfg.RequestInitiator = lowerOrDefault(cfg.RequestInitiator, defaults.RequestInitiator)
	if cfg.MaxResponseWaiters <= 0 {
		cfg.MaxResponseWaiters = defaults.MaxResponseWaiters
	}
	if cfg.MaxResponsePlans <= 0 {
		cfg.MaxResponsePlans = defaults.MaxResponsePlans
	}
	if cfg.RepairMaxHintsPerTxn <= 0 {
		cfg.RepairMaxHintsPerTxn = defaults.RepairMaxHintsPerTxn
	}
	if cfg.RepairMaxReplayChunksPerTxn <= 0 {
		cfg.RepairMaxReplayChunksPerTxn = defaults.RepairMaxReplayChunksPerTxn
	}
	if cfg.RepairMaxRoundsPerTxn <= 0 {
		cfg.RepairMaxRoundsPerTxn = defaults.RepairMaxRoundsPerTxn
	}
	if cfg.RepairRoundBackoff <= 0 {
		cfg.RepairRoundBackoff = defaults.RepairRoundBackoff
	}
	if cfg.ReverseRequestTTL <= 0 {
		cfg.ReverseRequestTTL = defaults.ReverseRequestTTL
	}
	if cfg.ReverseResultTTL <= 0 {
		cfg.ReverseResultTTL = defaults.ReverseResultTTL
	}
	if cfg.ReverseMaxPullsPerRequest <= 0 {
		cfg.ReverseMaxPullsPerRequest = defaults.ReverseMaxPullsPerRequest
	}
	if cfg.FECDataShards <= 0 {
		cfg.FECDataShards = defaults.FECDataShards
	}
	if cfg.FECParityShards <= 0 {
		cfg.FECParityShards = defaults.FECParityShards
	}
	if cfg.AdaptiveWindow <= 0 {
		cfg.AdaptiveWindow = defaults.AdaptiveWindow
	}
	if cfg.AdaptiveFragmentFloorBytes <= 0 {
		cfg.AdaptiveFragmentFloorBytes = defaults.AdaptiveFragmentFloorBytes
	}
	cfg.Fragmentation = cfg.Fragmentation.withDefaults()
	return cfg
}

func (s *Service) Config() ServiceConfig {
	if s == nil {
		return ServiceConfig{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Service) AddObserver(observer Observer) {
	if s == nil || observer == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observers = append(s.observers, observer)
}

func (s *Service) Planner() *FragmentPlanner {
	if s == nil {
		return nil
	}
	return s.planner
}

func (s *Service) SetLocalNode(node LocalNode) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.localNode = node
}

func (s *Service) LocalNode() LocalNode {
	if s == nil {
		return LocalNode{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.localNode
}

func (s *Service) UpsertConfiguredPeer(peer ConfiguredPeer) {
	if s == nil {
		return
	}
	key := strings.TrimSpace(peer.DeviceID)
	if key == "" {
		key = strings.TrimSpace(peer.NodeID)
	}
	if key == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configuredPeers[key] = peer
}

func (s *Service) resolveConfiguredPeerLocked(deviceID string) (ConfiguredPeer, bool) {
	if s == nil {
		return ConfiguredPeer{}, false
	}
	trimmed := strings.TrimSpace(deviceID)
	if trimmed == "" {
		return ConfiguredPeer{}, false
	}
	if peer, ok := s.configuredPeers[trimmed]; ok {
		return peer, true
	}
	for _, peer := range s.configuredPeers {
		if strings.EqualFold(strings.TrimSpace(peer.NodeID), trimmed) {
			return peer, true
		}
	}
	return ConfiguredPeer{}, false
}

func (s *Service) ResolveConfiguredPeer(deviceID string) (ConfiguredPeer, bool) {
	if s == nil {
		return ConfiguredPeer{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveConfiguredPeerLocked(deviceID)
}

func (s *Service) RememberRegisterChallenge(deviceID string, challenge RegisterChallenge) {
	if s == nil {
		return
	}
	trimmed := strings.TrimSpace(deviceID)
	if trimmed == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, peer := range s.configuredPeers {
		if !strings.EqualFold(strings.TrimSpace(peer.DeviceID), trimmed) && !strings.EqualFold(strings.TrimSpace(peer.NodeID), trimmed) {
			continue
		}
		peer.RegisterChallenge = challenge
		s.configuredPeers[key] = peer
	}
	if state, ok := s.peers[trimmed]; ok && state != nil {
		state.LastRegisterChallenge = challenge
		state.LastRegisterChallengeAt = time.Now().UTC()
	}
}

func (s *Service) ResolveConfiguredPeerByDeviceOrAddr(deviceID, addr string) (ConfiguredPeer, bool) {
	if peer, ok := s.ResolveConfiguredPeer(deviceID); ok {
		return peer, true
	}
	return s.ResolveConfiguredPeerByAddr(addr)
}

func (s *Service) ResolveConfiguredPeerByAddr(addr string) (ConfiguredPeer, bool) {
	if s == nil {
		return ConfiguredPeer{}, false
	}
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return ConfiguredPeer{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, peer := range s.configuredPeers {
		for _, candidate := range []string{strings.TrimSpace(peer.CallbackAddr), strings.TrimSpace(peer.RemoteAddr)} {
			if candidate != "" && strings.EqualFold(candidate, trimmed) {
				return peer, true
			}
		}
	}
	return ConfiguredPeer{}, false
}

func (s *Service) ListConfiguredPeers() []ConfiguredPeer {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]ConfiguredPeer, 0, len(s.configuredPeers))
	for _, item := range s.configuredPeers {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].DeviceID < items[j].DeviceID })
	return items
}

func (s *Service) ConfigureCatalogProvider(provider func() []gb28181profile.CatalogDevice) {
	if s == nil {
		return
	}
	if provider == nil {
		provider = func() []gb28181profile.CatalogDevice { return nil }
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.localCatalogProvider = provider
}

func (s *Service) SnapshotLocalCatalog() []gb28181profile.CatalogDevice {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	provider := s.localCatalogProvider
	s.mu.RUnlock()
	if provider == nil {
		return nil
	}
	items := provider()
	out := make([]gb28181profile.CatalogDevice, len(items))
	copy(out, items)
	return out
}

func (s *Service) RememberPendingInvite(item PendingInvite) {
	if s == nil {
		return
	}
	callID := strings.TrimSpace(item.CallID)
	if callID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingInvites[callID] = item
}

func (s *Service) ConsumePendingInvite(callID string) (PendingInvite, bool) {
	if s == nil {
		return PendingInvite{}, false
	}
	trimmed := strings.TrimSpace(callID)
	if trimmed == "" {
		return PendingInvite{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.pendingInvites[trimmed]
	if ok {
		delete(s.pendingInvites, trimmed)
	}
	return item, ok
}

func (s *Service) HandleRegister(deviceID, remoteAddr, callbackAddr, transport string, expires time.Duration) *PeerState {
	return s.updatePeerRegistration(deviceID, remoteAddr, callbackAddr, transport, expires, true)
}

func (s *Service) AcknowledgeRegister(deviceID, remoteAddr, callbackAddr, transport string, expires time.Duration) *PeerState {
	return s.updatePeerRegistration(deviceID, remoteAddr, callbackAddr, transport, expires, false)
}

func (s *Service) updatePeerRegistration(deviceID, remoteAddr, callbackAddr, transport string, expires time.Duration, notify bool) *PeerState {
	if s == nil {
		return nil
	}
	if expires <= 0 {
		expires = s.cfg.RegisterExpires
	}
	now := time.Now().UTC()
	state := s.ensurePeer(deviceID)
	s.mu.Lock()
	firstRegistration := state.LastRegisterAt.IsZero() || state.RegisterExpiresAt.IsZero() || now.After(state.RegisterExpiresAt)
	state.RemoteAddr = strings.TrimSpace(remoteAddr)
	state.CallbackAddr = strings.TrimSpace(callbackAddr)
	state.Transport = firstNonEmpty(strings.TrimSpace(transport), "udp")
	state.LastRegisterAt = now
	state.RegisterExpiresAt = now.Add(expires)
	clone := state.Clone()
	s.mu.Unlock()
	s.logger.Info("gb28181 peer registered", "device_id", strings.TrimSpace(deviceID), "remote", strings.TrimSpace(remoteAddr), "transport", clone.Transport)
	if notify && firstRegistration {
		s.notifyPeerRegistered(*clone)
	}
	return clone
}

func (s *Service) UnregisterPeer(deviceID string) {
	if s == nil {
		return
	}
	trimmedDeviceID := strings.TrimSpace(deviceID)
	if trimmedDeviceID == "" {
		return
	}
	s.mu.Lock()
	delete(s.peers, trimmedDeviceID)
	delete(s.subscriptions, trimmedDeviceID)
	s.mu.Unlock()
	s.logger.Info("gb28181 peer unregistered", "device_id", trimmedDeviceID)
	s.notifyPeerUnregistered(trimmedDeviceID)
}

func (s *Service) HandleKeepalive(deviceID, status string) *PeerState {
	if s == nil {
		return nil
	}
	state := s.ensurePeer(deviceID)
	now := time.Now().UTC()
	status = firstNonEmpty(strings.TrimSpace(status), "OK")
	s.mu.Lock()
	state.LastKeepaliveAt = now
	state.LastKeepaliveStatus = status
	clone := state.Clone()
	s.mu.Unlock()
	s.logger.Info("gb28181 keepalive", "device_id", strings.TrimSpace(deviceID), "status", status)
	return clone
}

func (s *Service) UpsertRemoteCatalogResource(peerDeviceID string, item gb28181profile.CatalogDevice) RemoteCatalogResource {
	if s == nil {
		return RemoteCatalogResource{}
	}
	now := time.Now().UTC()
	peerDeviceID = strings.TrimSpace(peerDeviceID)
	resourceCode := strings.TrimSpace(item.DeviceID)
	entry := RemoteCatalogResource{PeerDeviceID: peerDeviceID, ResourceCode: resourceCode, Name: strings.TrimSpace(item.Name), MethodList: strings.TrimSpace(item.MethodList), ResponseMode: strings.TrimSpace(item.ResponseMode), PublishedAt: now}
	key := peerDeviceID + ":" + resourceCode
	s.mu.Lock()
	s.remoteCatalog[key] = entry
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return entry
}

func (s *Service) UpsertReverseProxyIntent(intent ReverseProxyIntent) ReverseProxyIntent {
	if s == nil {
		return ReverseProxyIntent{}
	}
	intent.IntentID = strings.TrimSpace(intent.IntentID)
	if intent.IntentID == "" {
		intent.IntentID = strings.TrimSpace(intent.RequestID)
	}
	if intent.IntentID == "" {
		intent.IntentID = strings.TrimSpace(intent.PeerDeviceID) + ":" + strings.TrimSpace(intent.ResourceCode)
	}
	now := time.Now().UTC()
	intent.UpdatedAt = now
	if strings.TrimSpace(intent.State) == "" {
		intent.State = "notified"
	}
	if s.cfg.ReverseRequestTTL > 0 {
		intent.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
	}
	s.mu.Lock()
	if existing, ok := s.reverseIntents[intent.IntentID]; ok {
		if strings.TrimSpace(intent.State) == "" {
			intent.State = existing.State
		}
		if strings.TrimSpace(intent.InviteStatus) == "" {
			intent.InviteStatus = existing.InviteStatus
		}
		if intent.InviteRequestedAt.IsZero() {
			intent.InviteRequestedAt = existing.InviteRequestedAt
		}
		if intent.InviteAckedAt.IsZero() {
			intent.InviteAckedAt = existing.InviteAckedAt
		}
		if intent.PullRequestedAt.IsZero() {
			intent.PullRequestedAt = existing.PullRequestedAt
		}
		if intent.PulledAt.IsZero() {
			intent.PulledAt = existing.PulledAt
		}
		if intent.ResponseReadyAt.IsZero() {
			intent.ResponseReadyAt = existing.ResponseReadyAt
		}
		if intent.CompletedAt.IsZero() {
			intent.CompletedAt = existing.CompletedAt
		}
		if intent.ExpiresAt.IsZero() {
			intent.ExpiresAt = existing.ExpiresAt
		}
		if intent.ResponseStatusCode == 0 {
			intent.ResponseStatusCode = existing.ResponseStatusCode
		}
		if strings.TrimSpace(intent.ResponseReason) == "" {
			intent.ResponseReason = existing.ResponseReason
		}
		if intent.ResponseBodyBytes == 0 {
			intent.ResponseBodyBytes = existing.ResponseBodyBytes
		}
		if strings.TrimSpace(intent.LastError) == "" {
			intent.LastError = existing.LastError
		}
	}
	s.reverseIntents[intent.IntentID] = intent
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return intent
}

func (s *Service) MarkReverseProxyIntentInviteStatus(intentID, status, lastError string) ReverseProxyIntent {
	if s == nil {
		return ReverseProxyIntent{}
	}
	trimmed := strings.TrimSpace(intentID)
	if trimmed == "" {
		return ReverseProxyIntent{}
	}
	now := time.Now().UTC()
	s.mu.Lock()
	intent := s.reverseIntents[trimmed]
	intent.IntentID = trimmed
	intent.InviteStatus = strings.TrimSpace(status)
	intent.LastError = strings.TrimSpace(lastError)
	intent.InviteRequestedAt = now
	intent.UpdatedAt = now
	intent.PullRequestedAt = now
	if s.cfg.ReverseRequestTTL > 0 {
		intent.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
	}
	if strings.Contains(strings.TrimSpace(status), "failed") || strings.Contains(strings.TrimSpace(status), "missing") || strings.Contains(strings.TrimSpace(status), "disabled") {
		intent.State = "invite_failed"
	} else if strings.TrimSpace(status) != "" {
		intent.State = "invite_sent"
	}
	s.reverseIntents[trimmed] = intent
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return intent
}

func (s *Service) MarkReverseProxyIntentInviteAcked(intentID string) ReverseProxyIntent {
	if s == nil {
		return ReverseProxyIntent{}
	}
	trimmed := strings.TrimSpace(intentID)
	if trimmed == "" {
		return ReverseProxyIntent{}
	}
	now := time.Now().UTC()
	s.mu.Lock()
	intent := s.reverseIntents[trimmed]
	intent.IntentID = trimmed
	intent.InviteStatus = "invite_acked"
	intent.InviteAckedAt = now
	intent.UpdatedAt = now
	intent.State = "invite_acked"
	if s.cfg.ReverseRequestTTL > 0 {
		intent.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
	}
	s.reverseIntents[trimmed] = intent
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return intent
}

func (s *Service) MarkReverseProxyIntentPulled(intentID, requestID string) ReverseProxyIntent {
	if s == nil {
		return ReverseProxyIntent{}
	}
	trimmed := strings.TrimSpace(intentID)
	if trimmed == "" {
		trimmed = strings.TrimSpace(requestID)
	}
	if trimmed == "" {
		return ReverseProxyIntent{}
	}
	now := time.Now().UTC()
	s.mu.Lock()
	intent := s.reverseIntents[trimmed]
	intent.IntentID = trimmed
	if strings.TrimSpace(intent.RequestID) == "" {
		intent.RequestID = strings.TrimSpace(requestID)
	}
	intent.PulledAt = now
	intent.UpdatedAt = now
	intent.State = "request_pulled"
	if s.cfg.ReverseRequestTTL > 0 {
		intent.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
	}
	s.reverseIntents[trimmed] = intent
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return intent
}

func (s *Service) MarkReverseProxyIntentResponseReady(intentID, requestID string) ReverseProxyIntent {
	if s == nil {
		return ReverseProxyIntent{}
	}
	trimmed := strings.TrimSpace(intentID)
	if trimmed == "" {
		trimmed = strings.TrimSpace(requestID)
	}
	if trimmed == "" {
		return ReverseProxyIntent{}
	}
	now := time.Now().UTC()
	s.mu.Lock()
	intent := s.reverseIntents[trimmed]
	intent.IntentID = trimmed
	if strings.TrimSpace(intent.RequestID) == "" {
		intent.RequestID = strings.TrimSpace(requestID)
	}
	intent.ResponseReadyAt = now
	intent.UpdatedAt = now
	intent.State = "response_ready"
	if s.cfg.ReverseRequestTTL > 0 {
		intent.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
	}
	s.reverseIntents[trimmed] = intent
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return intent
}

func (s *Service) FindPendingReverseRequest(intentID, requestID string) (PendingReverseRequest, bool) {
	if s == nil {
		return PendingReverseRequest{}, false
	}
	keys := []string{strings.TrimSpace(requestID), strings.TrimSpace(intentID)}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, key := range keys {
		if key == "" {
			continue
		}
		item, ok := s.pendingReverse[key]
		if ok {
			return item.Clone(), true
		}
	}
	return PendingReverseRequest{}, false
}

func (s *Service) PullPendingReverseRequest(intentID, requestID string) ([]gb28181profile.DeviceControl, bool) {
	if s == nil {
		return nil, false
	}
	keys := []string{strings.TrimSpace(requestID), strings.TrimSpace(intentID)}
	now := time.Now().UTC()
	effectivePulls := s.effectiveResiliencePolicy().ReverseMaxPullsPerRequest
	s.mu.Lock()
	for _, key := range keys {
		if key == "" {
			continue
		}
		item, ok := s.pendingReverse[key]
		if !ok {
			continue
		}
		if effectivePulls > 0 && item.PulledCount >= effectivePulls {
			if intentID := strings.TrimSpace(item.IntentID); intentID != "" {
				intent := s.reverseIntents[intentID]
				intent.IntentID = intentID
				intent.RequestID = firstNonEmpty(strings.TrimSpace(intent.RequestID), strings.TrimSpace(item.RequestID))
				intent.State = "pull_rejected"
				intent.LastError = fmt.Sprintf("reverse pull limit exceeded max=%d", effectivePulls)
				intent.UpdatedAt = now
				s.reverseIntents[intentID] = intent
			}
			s.mu.Unlock()
			if s.reliability != nil {
				s.reliability.observeReversePullRejected()
			}
			_ = s.persistRuntimeState()
			return nil, false
		}
		item.PulledCount++
		item.LastPulledAt = now
		item.UpdatedAt = now
		item.Status = "pulled"
		if s.cfg.ReverseRequestTTL > 0 {
			item.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
		}
		s.pendingReverse[key] = item
		controls := append([]gb28181profile.DeviceControl(nil), item.Controls...)
		s.mu.Unlock()
		_ = s.persistRuntimeState()
		return controls, true
	}
	s.mu.Unlock()
	return nil, false
}

func (s *Service) SnapshotPendingReverseRequests() []PendingReverseRequest {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]PendingReverseRequest, 0, len(s.pendingReverse))
	for _, item := range s.pendingReverse {
		items = append(items, item.Clone())
	}
	sort.Slice(items, func(i, j int) bool { return items[i].RequestID < items[j].RequestID })
	return items
}

func (s *Service) SnapshotReverseProxyIntents() []ReverseProxyIntent {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]ReverseProxyIntent, 0, len(s.reverseIntents))
	for _, item := range s.reverseIntents {
		items = append(items, item.Clone())
	}
	sort.Slice(items, func(i, j int) bool { return items[i].IntentID < items[j].IntentID })
	return items
}

func (s *Service) RecordReverseProxyResult(control gb28181profile.DeviceControl) ReverseProxyResult {
	if s == nil {
		return ReverseProxyResult{}
	}
	requestID := strings.TrimSpace(control.RequestID)
	intentID := strings.TrimSpace(control.IntentID)
	if requestID == "" && intentID == "" {
		return ReverseProxyResult{}
	}
	now := time.Now().UTC()
	result := ReverseProxyResult{IntentID: intentID, RequestID: firstNonEmpty(requestID, intentID), StatusCode: control.StatusCode, Reason: strings.TrimSpace(control.Reason), BodyContentType: strings.TrimSpace(control.BodyContentType), BodyLength: func() int64 {
		if control.ContentLength > 0 {
			return control.ContentLength
		}
		if control.BodyLength > 0 {
			return control.BodyLength
		}
		return 0
	}(), ReceivedAt: now, CompletedAt: now}
	key := reverseResultKey(intentID, requestID)
	s.mu.Lock()
	pending, ok := s.pendingReverse[strings.TrimSpace(requestID)]
	if !ok && strings.TrimSpace(intentID) != "" {
		pending, ok = s.pendingReverse[strings.TrimSpace(intentID)]
	}
	if ok {
		result.PeerDeviceID = firstNonEmpty(strings.TrimSpace(pending.PeerDeviceID), strings.TrimSpace(result.PeerDeviceID))
		result.ResourceCode = firstNonEmpty(strings.TrimSpace(pending.ResourceCode), strings.TrimSpace(result.ResourceCode))
		pending.Status = "completed"
		pending.ResponseStatusCode = control.StatusCode
		pending.ResponseReason = strings.TrimSpace(control.Reason)
		pending.CompletedAt = now
		pending.UpdatedAt = now
		delete(s.pendingReverse, strings.TrimSpace(pending.RequestID))
		if strings.TrimSpace(pending.IntentID) != "" && strings.TrimSpace(pending.IntentID) != strings.TrimSpace(pending.RequestID) {
			delete(s.pendingReverse, strings.TrimSpace(pending.IntentID))
		}
	}
	intentKey := strings.TrimSpace(intentID)
	if intentKey == "" && ok {
		intentKey = strings.TrimSpace(pending.IntentID)
	}
	if intentKey == "" {
		intentKey = strings.TrimSpace(requestID)
	}
	if intentKey != "" {
		intent := s.reverseIntents[intentKey]
		intent.IntentID = intentKey
		intent.RequestID = firstNonEmpty(strings.TrimSpace(intent.RequestID), requestID)
		intent.PeerDeviceID = firstNonEmpty(strings.TrimSpace(intent.PeerDeviceID), result.PeerDeviceID)
		intent.ResourceCode = firstNonEmpty(strings.TrimSpace(intent.ResourceCode), result.ResourceCode)
		intent.ResponseStatusCode = control.StatusCode
		intent.ResponseReason = strings.TrimSpace(control.Reason)
		intent.ResponseBodyBytes = result.BodyLength
		intent.CompletedAt = now
		intent.UpdatedAt = now
		intent.State = "completed"
		intent.LastError = ""
		if s.cfg.ReverseResultTTL > 0 {
			intent.ExpiresAt = now.Add(s.cfg.ReverseResultTTL)
		}
		s.reverseIntents[intentKey] = intent
		result.IntentID = intentKey
		result.PeerDeviceID = firstNonEmpty(strings.TrimSpace(result.PeerDeviceID), strings.TrimSpace(intent.PeerDeviceID))
		result.ResourceCode = firstNonEmpty(strings.TrimSpace(result.ResourceCode), strings.TrimSpace(intent.ResourceCode))
	}
	if s.reverseResults == nil {
		s.reverseResults = map[string]ReverseProxyResult{}
	}
	if existing, ok := s.reverseResults[key]; ok && existing.StatusCode == result.StatusCode && existing.Reason == result.Reason && existing.BodyLength == result.BodyLength {
		result = existing
	} else {
		s.reverseResults[key] = result
	}
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return result
}

func (s *Service) SnapshotReverseProxyResults() []ReverseProxyResult {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]ReverseProxyResult, 0, len(s.reverseResults))
	for _, item := range s.reverseResults {
		items = append(items, item.Clone())
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CompletedAt.Equal(items[j].CompletedAt) {
			return items[i].RequestID < items[j].RequestID
		}
		return items[i].CompletedAt.Before(items[j].CompletedAt)
	})
	return items
}

func (s *Service) SnapshotRemoteCatalogResources() []RemoteCatalogResource {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]RemoteCatalogResource, 0, len(s.remoteCatalog))
	for _, item := range s.remoteCatalog {
		items = append(items, item.Clone())
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].PeerDeviceID == items[j].PeerDeviceID {
			return items[i].ResourceCode < items[j].ResourceCode
		}
		return items[i].PeerDeviceID < items[j].PeerDeviceID
	})
	return items
}

func (s *Service) IsPeerResponseRouteReady(deviceID string, resourceCode string, now time.Time) (PeerState, bool) {
	if s == nil {
		return PeerState{}, false
	}
	deviceID = strings.TrimSpace(deviceID)
	resourceCode = strings.TrimSpace(resourceCode)
	peer, ok := s.FindPeer(deviceID)
	if !ok {
		return PeerState{}, false
	}
	if resourceCode == "" {
		return peer, true
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	state := s.peers[deviceID]
	if state == nil {
		return PeerState{}, false
	}
	if item, ok := s.remoteCatalog[deviceID+":"+resourceCode]; ok && !item.PublishedAt.IsZero() {
		return peer, true
	}
	if !state.LastCatalogNotifyAt.IsZero() && now.Sub(state.LastCatalogNotifyAt) <= s.peerFreshnessTTL()*2 {
		return peer, true
	}
	return PeerState{}, false
}

func (s *Service) UpdatePeerCapabilities(deviceID string, item gb28181profile.CatalogDevice) *PeerState {
	if s == nil {
		return nil
	}
	state := s.ensurePeer(deviceID)
	s.mu.Lock()
	state.SupportsFragmentation = item.SupportsRequestFragmentation
	state.SupportsBodyGzip = item.SupportsRequestBodyEncodingGzip
	state.MaxInlineResponseBody = item.MaxInlineResponseBody
	state.MaxRequestBody = item.MaxRequestBody
	state.LastCatalogNotifyAt = time.Now().UTC()
	clone := state.Clone()
	s.mu.Unlock()
	return clone
}

func (s *Service) MarkCatalogSubscriptionRequested(deviceID string, expires time.Duration) *CatalogSubscription {
	if s == nil {
		return nil
	}
	if expires <= 0 {
		expires = s.cfg.SubscriptionTTL
	}
	now := time.Now().UTC()
	deviceID = strings.TrimSpace(deviceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	peer := s.ensurePeerLocked(deviceID)
	peer.SubscribedAt = now
	peer.SubscriptionExpiresAt = now.Add(expires)
	item := s.subscriptions[deviceID]
	if item == nil {
		item = &CatalogSubscription{DeviceID: deviceID, SubscriptionID: deviceID}
	}
	item.ExpiresAt = now.Add(expires)
	item.LastRefreshAt = now
	if strings.TrimSpace(item.SubscriptionID) == "" {
		item.SubscriptionID = deviceID
	}
	s.subscriptions[deviceID] = item
	return item.Clone()
}

func (s *Service) BeginCatalogSubscription(deviceID string, dialog DialogState, expires time.Duration) *CatalogSubscription {
	if s == nil {
		return nil
	}
	if expires <= 0 {
		expires = s.cfg.SubscriptionTTL
	}
	now := time.Now().UTC()
	deviceID = strings.TrimSpace(deviceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	peer := s.ensurePeerLocked(deviceID)
	peer.SubscribedAt = now
	peer.SubscriptionExpiresAt = now.Add(expires)
	peer.SubscribeDialog = dialog
	item := &CatalogSubscription{DeviceID: deviceID, SubscriptionID: strings.TrimSpace(dialog.SubscriptionID), Dialog: dialog, ExpiresAt: now.Add(expires), LastRefreshAt: now}
	s.subscriptions[deviceID] = item
	s.logger.Info("gb28181 catalog subscription updated", "device_id", deviceID, "subscription_id", item.SubscriptionID, "expires_at", item.ExpiresAt)
	return item.Clone()
}

func (s *Service) ShouldRefreshCatalogSubscription(deviceID string, now time.Time) bool {
	if s == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	item := s.subscriptions[strings.TrimSpace(deviceID)]
	if item == nil {
		return true
	}
	return now.Add(30 * time.Second).After(item.ExpiresAt)
}

func (s *Service) ShouldSendKeepalive(deviceID string, now time.Time) bool {
	if s == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	peer := s.peers[strings.TrimSpace(deviceID)]
	if peer == nil {
		return false
	}
	if peer.LastKeepaliveAt.IsZero() {
		return true
	}
	return now.Sub(peer.LastKeepaliveAt) >= s.cfg.HeartbeatInterval
}

func (s *Service) BuildKeepalive(deviceID string, sn int, status string) []byte {
	return gb28181profile.BuildKeepalive(deviceID, sn, status)
}
func (s *Service) BuildCatalogQuery(deviceID string, sn int) []byte {
	return gb28181profile.BuildCatalogQuery(deviceID, sn)
}
func (s *Service) BuildCatalogNotify(deviceID string, sn int, devices []gb28181profile.CatalogDevice) ([]byte, error) {
	return gb28181profile.Marshal(gb28181profile.CatalogNotify{CmdType: "Catalog", SN: sn, DeviceID: strings.TrimSpace(deviceID), SumNum: len(devices), DeviceList: devices})
}

func (s *Service) PlanRequest(control gb28181profile.DeviceControl) (*FragmentPlan, error) {
	if s == nil || s.planner == nil {
		return nil, fmt.Errorf("gb28181 planner is not initialized")
	}
	policy := s.effectiveResiliencePolicy()
	plan, err := s.plannerForPolicy(policy).PlanRequest(control)
	if err != nil {
		return nil, err
	}
	s.annotatePlanResilience(plan, policy)
	return plan, nil
}

func (s *Service) PlanResponse(control gb28181profile.DeviceControl) (*FragmentPlan, error) {
	if s == nil || s.planner == nil {
		return nil, fmt.Errorf("gb28181 planner is not initialized")
	}
	if strings.EqualFold(strings.TrimSpace(control.ResponseMode), "inline") {
		return &FragmentPlan{Mode: "inline", Control: control}, nil
	}
	policy := s.effectiveResiliencePolicy()
	plan, err := s.plannerForPolicy(policy).PlanResponse(control)
	if err != nil {
		return nil, err
	}
	s.annotatePlanResilience(plan, policy)
	return plan, nil
}

func (s *Service) plannerForPolicy(policy EffectiveResiliencePolicy) *FragmentPlanner {
	if s == nil || s.planner == nil {
		return NewFragmentPlanner(DefaultFragmentationConfig())
	}
	cfg := s.cfg.Fragmentation
	changed := false
	if policy.TargetRawChunkBytes > 0 && policy.TargetRawChunkBytes < cfg.TargetRawChunkBytes {
		cfg.TargetRawChunkBytes = policy.TargetRawChunkBytes
		changed = true
	}
	if policy.InlineMessageBudgetBytes > 0 {
		targetBudget := policy.InlineMessageBudgetBytes + cfg.EnvelopeReserveBytes
		if targetBudget > 0 && targetBudget < cfg.SIPMessageBudgetBytes {
			cfg.SIPMessageBudgetBytes = targetBudget
			changed = true
		}
	}
	if !changed {
		return s.planner
	}
	return NewFragmentPlanner(cfg)
}

func (s *Service) annotatePlanResilience(plan *FragmentPlan, policy EffectiveResiliencePolicy) {
	if s == nil || plan == nil {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(plan.Mode), "fragmented") {
		return
	}
	if policy.FECEnabled {
		protected := len(plan.Chunks)
		applyFECHeaders(plan, s.cfg.FECDataShards, s.cfg.FECParityShards)
		if s.reliability != nil {
			s.reliability.observeFECProtectedPlan(protected)
			s.reliability.observeFECParityChunks(len(plan.Chunks) - protected)
		}
	}
}

func (s *Service) limitReplayControls(requestID string, controls []gb28181profile.DeviceControl) []gb28181profile.DeviceControl {
	if s == nil || len(controls) == 0 {
		return controls
	}
	maxReplay := s.effectiveResiliencePolicy().MaxReplayChunksPerTxn
	if maxReplay <= 0 {
		return controls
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
		s.markTunnelTransactionRepairReplaySuppressed(requestID, countReplayChunks(controls))
		if s.reliability != nil {
			s.reliability.observeRepairReplaySuppressed(countReplayChunks(controls))
		}
		return nil
	}
	chunkSeen := 0
	out := make([]gb28181profile.DeviceControl, 0, len(controls))
	for _, control := range controls {
		stage := strings.TrimSpace(control.TunnelStage)
		if stage == TunnelStageResponseChunk || stage == TunnelStageRequestFragmentChunk {
			if chunkSeen >= remaining {
				continue
			}
			chunkSeen++
		}
		out = append(out, control)
	}
	suppressed := countReplayChunks(controls) - countReplayChunks(out)
	if suppressed > 0 {
		s.markTunnelTransactionRepairReplaySuppressed(requestID, suppressed)
		if s.reliability != nil {
			s.reliability.observeRepairReplaySuppressed(suppressed)
		}
	}
	return out
}

func (s *Service) HandleInboundControl(callID string, control gb28181profile.DeviceControl) (gb28181profile.DeviceControl, bool, error) {
	if s == nil {
		return gb28181profile.DeviceControl{}, false, fmt.Errorf("nil gb28181 service")
	}
	stage := strings.TrimSpace(control.TunnelStage)
	requestID := strings.TrimSpace(control.RequestID)
	responseCallID := "response:" + strings.TrimSpace(callID)
	if requestID != "" {
		s.markTunnelTransactionStage(requestID, stage, control)
	}
	if s.reliability != nil {
		s.reliability.observeStage(stage)
	}
	switch stage {
	case TunnelStageRequestFragmentStart:
		err := s.fragments.MergeStart(callID, control)
		if err == nil {
			_ = s.persistRuntimeState()
		}
		return gb28181profile.DeviceControl{}, false, err
	case TunnelStageRequestFragmentChunk:
		var err error
		if isFECParityControl(control) {
			err = s.fragments.MergeParityChunk(callID, control)
		} else {
			err = s.fragments.MergeChunk(callID, control)
		}
		if err == nil {
			_ = s.persistRuntimeState()
		}
		return gb28181profile.DeviceControl{}, false, err
	case TunnelStageRequestFragmentCommit:
		item, err := s.fragments.Finalize(callID, control)
		if err != nil {
			if s.tryScheduleRepairHint(callID, control, TunnelStageRequestRepairHint, err) {
				_ = s.persistRuntimeState()
				return gb28181profile.DeviceControl{}, false, nil
			}
			class := classifyRepairFailure(err)
			s.markTunnelTransactionRepairFailure(strings.TrimSpace(control.RequestID), class, err)
			if s.reliability != nil {
				s.reliability.observeRepairFailure(class)
			}
			return gb28181profile.DeviceControl{}, false, err
		}
		_ = s.persistRuntimeState()
		return item, true, nil
	case TunnelStageRequestFragmentAbort:
		s.fragments.Abort(callID, requestID)
		_ = s.persistRuntimeState()
		return gb28181profile.DeviceControl{}, false, nil
	case TunnelStageResponseStart:
		err := s.fragments.MergeStart(responseCallID, control)
		if err == nil {
			_ = s.persistRuntimeState()
		}
		return gb28181profile.DeviceControl{}, false, err
	case TunnelStageResponseChunk:
		var err error
		if isFECParityControl(control) {
			err = s.fragments.MergeParityChunk(responseCallID, control)
		} else {
			err = s.fragments.MergeChunk(responseCallID, control)
		}
		if err == nil {
			_ = s.persistRuntimeState()
		}
		return gb28181profile.DeviceControl{}, false, err
	case TunnelStageResponseEnd:
		var item gb28181profile.DeviceControl
		var err error
		if control.ChunkTotal > 0 || control.BodySHA256 != "" {
			item, err = s.fragments.Finalize(responseCallID, control)
		} else {
			item = control
		}
		if err != nil {
			if strings.Contains(err.Error(), "request fragment missing start") {
				return gb28181profile.DeviceControl{}, false, nil
			}
			if s.tryScheduleRepairHint(responseCallID, control, TunnelStageResponseRepairHint, err) {
				_ = s.persistRuntimeState()
				return gb28181profile.DeviceControl{}, false, nil
			}
			class := classifyRepairFailure(err)
			s.markTunnelTransactionRepairFailure(strings.TrimSpace(control.RequestID), class, err)
			if s.reliability != nil {
				s.reliability.observeRepairFailure(class)
			}
			return gb28181profile.DeviceControl{}, false, err
		}
		s.completeTunnelTransaction(strings.TrimSpace(item.RequestID), &item)
		s.deliverResponse(item)
		_ = s.persistRuntimeState()
		return item, true, nil
	case TunnelStageRequestRepairHint, TunnelStageResponseRepairHint:
		if s.reliability != nil {
			s.reliability.observeRepairHintReceived()
		}
		s.markTunnelTransactionRepairHint(strings.TrimSpace(control.RequestID), parseRepairHint(control), stage)
		s.deliverResponse(control)
		return control, false, nil
	default:
		if strings.HasPrefix(stage, "Response") {
			s.completeTunnelTransaction(strings.TrimSpace(control.RequestID), &control)
			s.deliverResponse(control)
			_ = s.persistRuntimeState()
		}
		return control, true, nil
	}
}

func (s *Service) StoreRepairPlan(requestID string, controls []gb28181profile.DeviceControl) {
	if s == nil {
		return
	}
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" || len(controls) == 0 {
		return
	}
	copied := make([]gb28181profile.DeviceControl, len(controls))
	copy(copied, controls)
	s.mu.Lock()
	if s.repairPlans == nil {
		s.repairPlans = map[string][]gb28181profile.DeviceControl{}
	}
	s.repairPlans[trimmed] = copied
	s.mu.Unlock()
	_ = s.persistRuntimeState()
}

func (s *Service) ConsumeRepairPlan(requestID string) ([]gb28181profile.DeviceControl, bool) {
	if s == nil {
		return nil, false
	}
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	controls, ok := s.repairPlans[trimmed]
	if !ok {
		return nil, false
	}
	delete(s.repairPlans, trimmed)
	copied := make([]gb28181profile.DeviceControl, len(controls))
	copy(copied, controls)
	return copied, true
}

func (s *Service) SnapshotFragmentStore() FragmentStoreStats {
	if s == nil || s.fragments == nil {
		return FragmentStoreStats{}
	}
	return s.fragments.Snapshot()
}

func (s *Service) SnapshotReliability() ReliabilitySnapshot {
	if s == nil || s.reliability == nil {
		return ReliabilitySnapshot{}
	}
	return s.reliability.Snapshot()
}

func (s *Service) SnapshotServiceConfig() ServiceConfig {
	if s == nil {
		return ServiceConfig{}
	}
	return s.cfg
}

func (s *Service) SnapshotFragmentAssemblies() []FragmentAssemblySnapshot {
	if s == nil || s.fragments == nil {
		return nil
	}
	return s.fragments.SnapshotAssemblies()
}

func (s *Service) tryScheduleRepairHint(callID string, control gb28181profile.DeviceControl, stage string, err error) bool {
	if s == nil || !s.cfg.RepairFeedbackEnabled || err == nil {
		return false
	}
	missingErr, ok := err.(*FragmentMissingError)
	if !ok || len(missingErr.Missing) == 0 {
		return false
	}
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" || !s.allowRepairHint(requestID) {
		return false
	}
	hint := buildRepairHintControl(control, stage, missingErr.Missing)
	s.StoreRepairPlan(requestID, []gb28181profile.DeviceControl{hint})
	s.markTunnelTransactionRepairHint(requestID, missingErr.Missing, stage)
	if s.reliability != nil {
		s.reliability.observeGap(missingErr.Missing)
		s.reliability.observeRepairHintSent(stage)
	}
	_ = callID
	return true
}

func (s *Service) allowRepairHint(requestID string) bool {
	if s == nil {
		return false
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return false
	}
	policy := s.effectiveResiliencePolicy()
	maxHints := policy.MaxHintsPerTxn
	if maxHints <= 0 {
		return true
	}
	s.mu.RLock()
	item := s.transactions[requestID]
	s.mu.RUnlock()
	if item == nil {
		return true
	}
	if policy.MaxRoundsPerTxn > 0 && item.RepairRoundCount >= policy.MaxRoundsPerTxn {
		if s.reliability != nil {
			s.reliability.observeRepairRoundLimit()
		}
		return false
	}
	if s.cfg.RepairAdaptiveBudget {
		if item.LongTransaction {
			maxHints++
		}
		if item.RepairReplaySuppressed > 0 {
			maxHints++
		}
	}
	return item.RepairHintCount < maxHints
}

func (s *Service) StoreResponsePlan(requestID string, controls []gb28181profile.DeviceControl) {
	if s == nil {
		return
	}
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" || len(controls) == 0 {
		return
	}
	copied := make([]gb28181profile.DeviceControl, len(controls))
	copy(copied, controls)
	s.mu.Lock()
	if s.cfg.MaxResponsePlans > 0 && len(s.responsePlans) >= s.cfg.MaxResponsePlans {
		var oldestKey string
		var oldestTime time.Time
		for key, item := range s.responsePlans {
			if oldestKey == "" || item.UpdatedAt.Before(oldestTime) {
				oldestKey = key
				oldestTime = item.UpdatedAt
			}
		}
		if oldestKey != "" {
			delete(s.responsePlans, oldestKey)
		}
	}
	now := time.Now().UTC()
	s.responsePlans[trimmed] = cachedResponsePlan{Controls: copied, UpdatedAt: now}
	if pending, ok := s.pendingReverse[trimmed]; ok {
		pending.Status = "response_ready"
		pending.UpdatedAt = now
		if s.cfg.ReverseRequestTTL > 0 {
			pending.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
		}
		s.pendingReverse[trimmed] = pending
		intent := s.reverseIntents[strings.TrimSpace(pending.IntentID)]
		intent.IntentID = firstNonEmpty(strings.TrimSpace(intent.IntentID), strings.TrimSpace(pending.IntentID))
		intent.RequestID = firstNonEmpty(strings.TrimSpace(intent.RequestID), trimmed)
		intent.PeerDeviceID = firstNonEmpty(strings.TrimSpace(intent.PeerDeviceID), strings.TrimSpace(pending.PeerDeviceID))
		intent.ResourceCode = firstNonEmpty(strings.TrimSpace(intent.ResourceCode), strings.TrimSpace(pending.ResourceCode))
		intent.ResponseReadyAt = now
		intent.UpdatedAt = now
		intent.State = "response_ready"
		if s.cfg.ReverseRequestTTL > 0 {
			intent.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
		}
		s.reverseIntents[strings.TrimSpace(pending.IntentID)] = intent
	}
	s.mu.Unlock()
	_ = s.persistRuntimeState()
}

func (s *Service) FindResponsePlan(requestID string) ([]gb28181profile.DeviceControl, bool) {
	if s == nil {
		return nil, false
	}
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" {
		return nil, false
	}
	s.mu.RLock()
	cached, ok := s.responsePlans[trimmed]
	s.mu.RUnlock()
	if !ok || len(cached.Controls) == 0 {
		return nil, false
	}
	copied := make([]gb28181profile.DeviceControl, len(cached.Controls))
	copy(copied, cached.Controls)
	return copied, true
}

func (s *Service) CleanupCall(callID string) {
	if s != nil {
		s.fragments.CleanupCall(callID)
	}
}

func (s *Service) SnapshotPeers() []PeerState {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]PeerState, 0, len(s.peers))
	for _, item := range s.peers {
		if item != nil {
			out = append(out, *item.Clone())
		}
	}
	return out
}

func (s *Service) StorePendingReverseRequest(item PendingReverseRequest) PendingReverseRequest {
	stored, _, _ := s.StorePendingReverseRequestIdempotent(item)
	return stored
}

func (s *Service) StorePendingReverseRequestIdempotent(item PendingReverseRequest) (PendingReverseRequest, string, error) {
	if s == nil {
		return PendingReverseRequest{}, "ignored", nil
	}
	item.IntentID = strings.TrimSpace(item.IntentID)
	item.RequestID = strings.TrimSpace(item.RequestID)
	item.PeerDeviceID = strings.TrimSpace(item.PeerDeviceID)
	item.ResourceCode = strings.TrimSpace(item.ResourceCode)
	item.RequestDigest = strings.TrimSpace(item.RequestDigest)
	if item.RequestID == "" {
		item.RequestID = item.IntentID
	}
	if item.IntentID == "" {
		item.IntentID = item.RequestID
	}
	if item.RequestID == "" || item.ResourceCode == "" {
		return PendingReverseRequest{}, "ignored", nil
	}
	now := time.Now().UTC()
	item.ControlCount = len(item.Controls)
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	if strings.TrimSpace(item.Status) == "" {
		item.Status = "pending"
	}
	if s.cfg.ReverseRequestTTL > 0 {
		item.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
	}
	key := item.RequestID
	s.mu.Lock()
	if existing, ok := s.pendingReverse[key]; ok {
		if existing.RequestDigest != "" && item.RequestDigest != "" && existing.RequestDigest != item.RequestDigest {
			s.mu.Unlock()
			return existing.Clone(), "conflict", fmt.Errorf("reverse request idempotency conflict request_id=%s", item.RequestID)
		}
		existing.UpdatedAt = now
		if s.cfg.ReverseRequestTTL > 0 {
			existing.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
		}
		if len(existing.Controls) == 0 && len(item.Controls) > 0 {
			existing.Controls = append([]gb28181profile.DeviceControl(nil), item.Controls...)
			existing.ControlCount = len(existing.Controls)
		}
		existing.RequestDigest = firstNonEmpty(strings.TrimSpace(existing.RequestDigest), strings.TrimSpace(item.RequestDigest))
		s.pendingReverse[key] = existing
		s.mu.Unlock()
		_ = s.persistRuntimeState()
		return existing.Clone(), "duplicate", nil
	}
	if s.pendingReverse == nil {
		s.pendingReverse = map[string]PendingReverseRequest{}
	}
	stored := item.Clone()
	stored.RequestDigest = firstNonEmpty(strings.TrimSpace(stored.RequestDigest), strings.TrimSpace(item.RequestDigest))
	s.pendingReverse[key] = stored
	if stored.IntentID != "" && stored.IntentID != key {
		s.pendingReverse[stored.IntentID] = stored
	}
	if existing, ok := s.reverseIntents[stored.IntentID]; ok {
		existing.RequestID = firstNonEmpty(strings.TrimSpace(existing.RequestID), stored.RequestID)
		existing.PeerDeviceID = firstNonEmpty(strings.TrimSpace(existing.PeerDeviceID), stored.PeerDeviceID)
		existing.ResourceCode = firstNonEmpty(strings.TrimSpace(existing.ResourceCode), stored.ResourceCode)
		existing.UpdatedAt = now
		if strings.TrimSpace(existing.State) == "" || existing.State == "notified" {
			existing.State = "request_cached"
		}
		if s.cfg.ReverseRequestTTL > 0 {
			existing.ExpiresAt = now.Add(s.cfg.ReverseRequestTTL)
		}
		s.reverseIntents[stored.IntentID] = existing
	}
	s.mu.Unlock()
	_ = s.persistRuntimeState()
	return stored, "created", nil
}

func (s *Service) FindReverseProxyOperation(id string) (ReverseProxyOperation, bool) {
	if s == nil {
		return ReverseProxyOperation{}, false
	}
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return ReverseProxyOperation{}, false
	}
	operation := ReverseProxyOperation{OperationID: trimmed}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if result, ok := s.reverseResults[trimmed]; ok {
		item := result.Clone()
		operation.Result = &item
		operation.RequestID = item.RequestID
		operation.IntentID = item.IntentID
		operation.PeerDeviceID = item.PeerDeviceID
		operation.ResourceCode = item.ResourceCode
		operation.HTTPStatus = item.StatusCode
		operation.Reason = item.Reason
		operation.State = "completed"
		operation.Done = true
		operation.TraceID = item.IntentID
		if intent, ok := s.reverseIntents[item.IntentID]; ok {
			copyIntent := intent.Clone()
			operation.Intent = &copyIntent
			operation.State = firstNonEmpty(strings.TrimSpace(copyIntent.State), operation.State)
			operation.TraceID = firstNonEmpty(strings.TrimSpace(copyIntent.IntentID), operation.TraceID)
		}
		return operation, true
	}
	if pending, ok := s.pendingReverse[trimmed]; ok {
		item := pending.Clone()
		operation.Pending = &item
		operation.RequestID = item.RequestID
		operation.IntentID = item.IntentID
		operation.PeerDeviceID = item.PeerDeviceID
		operation.ResourceCode = item.ResourceCode
		operation.State = firstNonEmpty(strings.TrimSpace(item.Status), "pending")
		operation.TraceID = item.IntentID
		if intent, ok := s.reverseIntents[item.IntentID]; ok {
			copyIntent := intent.Clone()
			operation.Intent = &copyIntent
			operation.State = firstNonEmpty(strings.TrimSpace(copyIntent.State), operation.State)
		}
		return operation, true
	}
	if intent, ok := s.reverseIntents[trimmed]; ok {
		copyIntent := intent.Clone()
		operation.Intent = &copyIntent
		operation.IntentID = copyIntent.IntentID
		operation.RequestID = copyIntent.RequestID
		operation.PeerDeviceID = copyIntent.PeerDeviceID
		operation.ResourceCode = copyIntent.ResourceCode
		operation.State = copyIntent.State
		operation.HTTPStatus = copyIntent.ResponseStatusCode
		operation.Reason = copyIntent.ResponseReason
		operation.Done = !copyIntent.CompletedAt.IsZero()
		operation.TraceID = copyIntent.IntentID
		if result, ok := s.reverseResults[reverseResultKey(copyIntent.IntentID, copyIntent.RequestID)]; ok {
			copyResult := result.Clone()
			operation.Result = &copyResult
			operation.Done = true
		}
		if pending, ok := s.pendingReverse[copyIntent.RequestID]; ok {
			copyPending := pending.Clone()
			operation.Pending = &copyPending
		}
		return operation, true
	}
	for _, intent := range s.reverseIntents {
		if strings.EqualFold(strings.TrimSpace(intent.RequestID), trimmed) {
			copyIntent := intent.Clone()
			operation.Intent = &copyIntent
			operation.IntentID = copyIntent.IntentID
			operation.RequestID = copyIntent.RequestID
			operation.PeerDeviceID = copyIntent.PeerDeviceID
			operation.ResourceCode = copyIntent.ResourceCode
			operation.State = copyIntent.State
			operation.HTTPStatus = copyIntent.ResponseStatusCode
			operation.Reason = copyIntent.ResponseReason
			operation.Done = !copyIntent.CompletedAt.IsZero()
			operation.TraceID = copyIntent.IntentID
			if result, ok := s.reverseResults[reverseResultKey(copyIntent.IntentID, copyIntent.RequestID)]; ok {
				copyResult := result.Clone()
				operation.Result = &copyResult
				operation.Done = true
			}
			if pending, ok := s.pendingReverse[copyIntent.RequestID]; ok {
				copyPending := pending.Clone()
				operation.Pending = &copyPending
			}
			return operation, true
		}
	}
	return ReverseProxyOperation{}, false
}

func (s *Service) SnapshotResilienceGovernance() ResilienceGovernanceSnapshot {
	policy, adaptiveWindow, reliability, pendingTotal, resultTotal, activeTxn := s.evaluateGovernance()
	alerts := make([]GovernanceAlert, 0, 6)
	if adaptiveWindow.FragmentGapDelta >= 2 {
		alerts = append(alerts, GovernanceAlert{Level: "warning", Code: "fragment_gap_recent", Message: "recent fragment gaps indicate weak network", Value: int64(adaptiveWindow.FragmentGapDelta)})
	}
	if adaptiveWindow.MissingChunkDelta >= 4 {
		alerts = append(alerts, GovernanceAlert{Level: "warning", Code: "missing_chunk_recent", Message: "recent missing chunks detected", Value: int64(adaptiveWindow.MissingChunkDelta)})
	}
	if adaptiveWindow.RepairFailureDelta >= 1 {
		alerts = append(alerts, GovernanceAlert{Level: "warning", Code: "repair_failure_recent", Message: "recent repair failures detected", Value: int64(adaptiveWindow.RepairFailureDelta)})
	}
	if adaptiveWindow.ReplaySuppressedDelta >= 4 {
		alerts = append(alerts, GovernanceAlert{Level: "warning", Code: "replay_suppressed_recent", Message: "recent replay suppression indicates constrained link budget", Value: int64(adaptiveWindow.ReplaySuppressedDelta)})
	}
	if adaptiveWindow.ReversePendingPeak >= 16 {
		alerts = append(alerts, GovernanceAlert{Level: "critical", Code: "reverse_backlog_recent", Message: "recent reverse pending backlog is high", Value: int64(adaptiveWindow.ReversePendingPeak)})
	}
	if adaptiveWindow.ActiveTransactionPeak >= 64 {
		alerts = append(alerts, GovernanceAlert{Level: "critical", Code: "active_txn_recent", Message: "recent active tunnel transaction count is high", Value: int64(adaptiveWindow.ActiveTransactionPeak)})
	}
	severity := policy.Severity
	if severity == "" {
		severity = "ok"
	}
	return ResilienceGovernanceSnapshot{GeneratedAt: time.Now().UTC(), Mode: policy.Mode, Severity: severity, EffectivePolicy: policy, AdaptiveWindow: adaptiveWindow, Alerts: alerts, Reliability: reliability, PendingReverseTotal: pendingTotal, ReverseResultTotal: resultTotal, ActiveTransactionTotal: activeTxn}
}

func (s *Service) FindTraceBundle(id string) (TraceBundle, bool) {
	if s == nil {
		return TraceBundle{}, false
	}
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return TraceBundle{}, false
	}
	bundle := TraceBundle{LookupKey: trimmed, EffectivePolicy: s.effectiveResiliencePolicy(), GovernanceSeverity: s.effectiveResiliencePolicy().Severity}
	if op, ok := s.FindReverseProxyOperation(trimmed); ok {
		bundle.Operation = &op
		lookup := firstNonEmpty(strings.TrimSpace(op.RequestID), strings.TrimSpace(op.IntentID), trimmed)
		s.mu.RLock()
		if tx := s.transactions[lookup]; tx != nil {
			copyTx := *tx
			bundle.Transaction = &copyTx
		}
		_, bundle.ResponsePlanCached = s.responsePlans[lookup]
		_, bundle.RepairPlanPending = s.repairPlans[lookup]
		if op.ResourceCode != "" && op.PeerDeviceID != "" {
			if item, ok := s.remoteCatalog[strings.TrimSpace(op.PeerDeviceID)+":"+strings.TrimSpace(op.ResourceCode)]; ok {
				copyCat := item.Clone()
				bundle.RemoteCatalog = &copyCat
			}
		}
		s.mu.RUnlock()
		return bundle, true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if tx := s.transactions[trimmed]; tx != nil {
		copyTx := *tx
		bundle.Transaction = &copyTx
		_, bundle.ResponsePlanCached = s.responsePlans[trimmed]
		_, bundle.RepairPlanPending = s.repairPlans[trimmed]
		return bundle, true
	}
	return TraceBundle{}, false
}

func (s *Service) effectiveResiliencePolicy() EffectiveResiliencePolicy {
	policy, _, _, _, _, _ := s.evaluateGovernance()
	return policy
}

func (s *Service) evaluateGovernance() (EffectiveResiliencePolicy, AdaptiveResilienceWindow, ReliabilitySnapshot, int, int, int) {
	policy := EffectiveResiliencePolicy{
		Mode:                      "normal",
		Severity:                  "ok",
		MaxHintsPerTxn:            s.cfg.RepairMaxHintsPerTxn,
		MaxReplayChunksPerTxn:     s.cfg.RepairMaxReplayChunksPerTxn,
		MaxRoundsPerTxn:           s.cfg.RepairMaxRoundsPerTxn,
		ReverseMaxPullsPerRequest: s.cfg.ReverseMaxPullsPerRequest,
		FECEnabled:                s.cfg.FECEnabled,
		TargetRawChunkBytes:       s.cfg.Fragmentation.TargetRawChunkBytes,
		InlineMessageBudgetBytes:  s.cfg.Fragmentation.SIPMessageBudgetBytes - s.cfg.Fragmentation.EnvelopeReserveBytes,
	}
	reliability := s.SnapshotReliability()
	s.mu.RLock()
	pendingTotal := len(s.pendingReverse)
	resultTotal := len(s.reverseResults)
	activeTxn := len(s.transactions)
	s.mu.RUnlock()
	adaptiveWindow := AdaptiveResilienceWindow{}
	if s.adaptive != nil {
		adaptiveWindow = s.adaptive.Observe(reliability, pendingTotal, resultTotal, activeTxn, time.Now().UTC())
	}
	weakNetwork := adaptiveWindow.FragmentGapDelta >= 2 || adaptiveWindow.MissingChunkDelta >= 4 || adaptiveWindow.RepairFailureDelta >= 1 || adaptiveWindow.ReplaySuppressedDelta >= 4
	degraded := adaptiveWindow.RepairFailureDelta >= 3 || adaptiveWindow.ReversePendingPeak >= 16 || adaptiveWindow.ActiveTransactionPeak >= 64 || adaptiveWindow.ReplaySuppressedDelta >= 8
	if reliability.FragmentGapDetectedTotal >= 8 || reliability.MissingChunkTotal >= 16 || reliability.RepairFailureMissingTotal > 0 {
		weakNetwork = true
	}
	if pendingTotal >= 32 || activeTxn >= 128 || reliability.RepairFailureDecodeTotal+reliability.RepairFailureQuotaTotal >= 4 {
		degraded = true
	}
	if weakNetwork {
		policy.Mode = "weak_network"
		policy.Severity = "warning"
		policy.MaxHintsPerTxn += 2
		policy.MaxReplayChunksPerTxn += maxIntHB(8, policy.MaxReplayChunksPerTxn/2)
		policy.MaxRoundsPerTxn += 2
		policy.ReverseMaxPullsPerRequest += 1
		policy.TargetRawChunkBytes = maxIntHB(s.cfg.AdaptiveFragmentFloorBytes, maxIntHB(1, s.cfg.Fragmentation.TargetRawChunkBytes/2))
		policy.InlineMessageBudgetBytes = maxIntHB(256, policy.InlineMessageBudgetBytes-128)
		if s.cfg.FECParityShards > 0 {
			policy.FECEnabled = true
		}
	}
	if degraded {
		policy.Mode = "degraded"
		policy.Severity = "critical"
		policy.MaxHintsPerTxn += 3
		policy.MaxReplayChunksPerTxn += maxIntHB(16, policy.MaxReplayChunksPerTxn)
		policy.MaxRoundsPerTxn += 4
		policy.ReverseMaxPullsPerRequest += 1
		policy.TargetRawChunkBytes = maxIntHB(s.cfg.AdaptiveFragmentFloorBytes, maxIntHB(1, s.cfg.Fragmentation.TargetRawChunkBytes/3))
		policy.InlineMessageBudgetBytes = maxIntHB(256, policy.InlineMessageBudgetBytes-256)
		if s.cfg.FECParityShards > 0 {
			policy.FECEnabled = true
		}
	}
	if policy.MaxHintsPerTxn <= 0 {
		policy.MaxHintsPerTxn = 1
	}
	if policy.MaxReplayChunksPerTxn <= 0 {
		policy.MaxReplayChunksPerTxn = 1
	}
	if policy.MaxRoundsPerTxn <= 0 {
		policy.MaxRoundsPerTxn = 1
	}
	if policy.ReverseMaxPullsPerRequest <= 0 {
		policy.ReverseMaxPullsPerRequest = 1
	}
	if policy.TargetRawChunkBytes <= 0 {
		policy.TargetRawChunkBytes = s.cfg.Fragmentation.TargetRawChunkBytes
	}
	if policy.InlineMessageBudgetBytes <= 0 {
		policy.InlineMessageBudgetBytes = maxIntHB(256, s.cfg.Fragmentation.SIPMessageBudgetBytes-s.cfg.Fragmentation.EnvelopeReserveBytes)
	}
	return policy, adaptiveWindow, reliability, pendingTotal, resultTotal, activeTxn
}

func maxIntHB(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func reverseResultKey(intentID, requestID string) string {
	if trimmed := strings.TrimSpace(requestID); trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(intentID)
}

func (s *Service) RunMaintenanceLoop(ctx context.Context, tick time.Duration) {
	if s == nil {
		return
	}
	if tick <= 0 {
		tick = 5 * time.Second
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.prune(now.UTC())
		}
	}
}

func (s *Service) ensurePeer(deviceID string) *PeerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensurePeerLocked(deviceID)
}

func (s *Service) ensurePeerLocked(deviceID string) *PeerState {
	deviceID = strings.TrimSpace(deviceID)
	if item, ok := s.peers[deviceID]; ok && item != nil {
		return item
	}
	item := &PeerState{DeviceID: deviceID, Transport: "udp"}
	s.peers[deviceID] = item
	return item
}

func (s *Service) prune(now time.Time) {
	var expiredPeers []string
	s.mu.Lock()
	for deviceID, item := range s.subscriptions {
		if item == nil || now.After(item.ExpiresAt) {
			delete(s.subscriptions, deviceID)
		}
	}
	for requestID, item := range s.responsePlans {
		if now.Sub(item.UpdatedAt) > s.cfg.Fragmentation.ReassemblyTTL {
			delete(s.responsePlans, requestID)
		}
	}
	s.pruneTransactions(now)
	for callID, invite := range s.pendingInvites {
		if now.Sub(invite.CreatedAt) > 2*time.Minute {
			delete(s.pendingInvites, callID)
		}
	}
	for key, item := range s.pendingReverse {
		if ttl := s.cfg.ReverseRequestTTL; ttl > 0 && now.Sub(item.UpdatedAt) > ttl {
			delete(s.pendingReverse, key)
			if reqID := strings.TrimSpace(item.RequestID); reqID != "" {
				delete(s.pendingReverse, reqID)
			}
			if intentID := strings.TrimSpace(item.IntentID); intentID != "" {
				delete(s.pendingReverse, intentID)
				intent := s.reverseIntents[intentID]
				if intent.IntentID != "" && intent.CompletedAt.IsZero() {
					intent.State = "expired"
					intent.LastError = firstNonEmpty(strings.TrimSpace(intent.LastError), "reverse request expired")
					intent.UpdatedAt = now
					intent.ExpiresAt = now
					s.reverseIntents[intentID] = intent
				}
			}
		}
	}
	for key, item := range s.reverseResults {
		if ttl := s.cfg.ReverseResultTTL; ttl > 0 && now.Sub(item.CompletedAt) > ttl {
			delete(s.reverseResults, key)
		}
	}
	for key, item := range s.reverseIntents {
		if ttl := s.cfg.ReverseRequestTTL; ttl > 0 && item.CompletedAt.IsZero() && now.Sub(item.UpdatedAt) > ttl {
			item.State = "expired"
			item.LastError = firstNonEmpty(strings.TrimSpace(item.LastError), "reverse intent expired")
			item.UpdatedAt = now
			item.ExpiresAt = now
			s.reverseIntents[key] = item
		}
		if ttl := s.cfg.ReverseResultTTL; ttl > 0 && !item.CompletedAt.IsZero() && now.Sub(item.CompletedAt) > ttl {
			delete(s.reverseIntents, key)
		}
	}
	for deviceID, item := range s.peers {
		if item == nil {
			delete(s.peers, deviceID)
			continue
		}
		if !item.RegisterExpiresAt.IsZero() && now.After(item.RegisterExpiresAt) {
			delete(s.peers, deviceID)
			expiredPeers = append(expiredPeers, deviceID)
		}
	}
	s.mu.Unlock()
	for _, deviceID := range expiredPeers {
		s.logger.Info("gb28181 peer expired", "device_id", deviceID)
		s.notifyPeerUnregistered(deviceID)
	}
}

func (s *Service) notifyPeerRegistered(peer PeerState) {
	for _, observer := range s.snapshotObservers() {
		observer.OnPeerRegistered(peer)
	}
}
func (s *Service) notifyPeerUnregistered(deviceID string) {
	for _, observer := range s.snapshotObservers() {
		observer.OnPeerUnregistered(deviceID)
	}
}
func (s *Service) snapshotObservers() []Observer {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Observer, len(s.observers))
	copy(out, s.observers)
	return out
}
