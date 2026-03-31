package gb28181

import (
	"context"
	"testing"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestPacketProcessorHandlesKeepalive(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	processor := NewPacketProcessor(service, nil)
	payload := gb28181profile.BuildKeepalive("34020000001320000001", 1, "OK")
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, Headers: map[string][]string{"Via": {"SIP/2.0/UDP 127.0.0.1:5060"}, "From": {"<sip:34020000001320000001@3402000000>"}, "To": {"<sip:34020000002000000001@3402000000>"}, "Call-ID": {"call-keepalive"}, "CSeq": {"1 MESSAGE"}}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", CmdType: "Keepalive", DeviceID: "34020000001320000001"}}}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses) = %d, want 1", len(responses))
	}
	peers := service.SnapshotPeers()
	if len(peers) != 1 {
		t.Fatalf("len(peers) = %d, want 1", len(peers))
	}
	if peers[0].DeviceID != "34020000001320000001" {
		t.Fatalf("peer device id = %q", peers[0].DeviceID)
	}
	if peers[0].LastKeepaliveAt.IsZero() {
		t.Fatal("expected keepalive timestamp to be updated")
	}
}

func TestPacketProcessorHandlesRegister(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	processor := NewPacketProcessor(service, nil)
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.0.0.20:5060", Headers: map[string][]string{"Via": {"SIP/2.0/UDP 127.0.0.1:5060"}, "From": {"<sip:34020000001320000001@3402000000>"}, "To": {"<sip:34020000001320000001@3402000000>"}, "Call-ID": {"call-register"}, "CSeq": {"1 REGISTER"}, "Contact": {"<sip:34020000001320000001@10.0.0.20:5060>"}, "Expires": {"3600"}}, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "REGISTER", transport.AttrRequestURI: "sip:34020000001320000001@3402000000", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "REGISTER", RequestURI: "sip:34020000001320000001@3402000000"}}}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses) = %d, want 1", len(responses))
	}
	peers := service.SnapshotPeers()
	if len(peers) != 1 {
		t.Fatalf("len(peers) = %d, want 1", len(peers))
	}
	if peers[0].RegisterExpiresAt.Sub(peers[0].LastRegisterAt) < time.Hour-time.Second {
		t.Fatalf("register expiry delta = %s, want about 1h", peers[0].RegisterExpiresAt.Sub(peers[0].LastRegisterAt))
	}
}

func TestSelectCachedReplayControlsForResponseRepairHint(t *testing.T) {
	controls := []gb28181profile.DeviceControl{
		{TunnelStage: TunnelStageResponseStart, RequestID: "req-1"},
		{TunnelStage: TunnelStageResponseChunk, RequestID: "req-1", ChunkIndex: 1},
		{TunnelStage: TunnelStageResponseChunk, RequestID: "req-1", ChunkIndex: 2},
		{TunnelStage: TunnelStageResponseChunk, RequestID: "req-1", ChunkIndex: 3},
		{TunnelStage: TunnelStageResponseEnd, RequestID: "req-1"},
	}
	hint := buildRepairHintControl(gb28181profile.DeviceControl{RequestID: "req-1", TunnelStage: TunnelStageResponseEnd}, TunnelStageResponseRepairHint, []int{2, 3})
	replay := selectCachedReplayControls(controls, hint)
	if len(replay) != 3 {
		t.Fatalf("len(replay) = %d, want 3", len(replay))
	}
	if replay[0].TunnelStage != TunnelStageResponseChunk || replay[0].ChunkIndex != 2 {
		t.Fatalf("unexpected first replay control: %+v", replay[0])
	}
	if replay[1].TunnelStage != TunnelStageResponseChunk || replay[1].ChunkIndex != 3 {
		t.Fatalf("unexpected second replay control: %+v", replay[1])
	}
	if replay[2].TunnelStage != TunnelStageResponseEnd {
		t.Fatalf("expected commit/end control, got %+v", replay[2])
	}
}

func TestAllowRepairHintHonorsLimit(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.RepairMaxHintsPerTxn = 1
	service := NewService(cfg, nil)
	if !service.allowRepairHint("req-1") {
		t.Fatal("expected first repair hint to be allowed")
	}
	service.markTunnelTransactionRepairHint("req-1", []int{1}, TunnelStageResponseRepairHint)
	if service.allowRepairHint("req-1") {
		t.Fatal("expected repair hint budget to be exhausted")
	}
}

type stubTunnelRequestHandler struct {
	called   bool
	controls []gb28181profile.DeviceControl
}

func (h *stubTunnelRequestHandler) HandleTunnelRequest(ctx context.Context, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	h.called = true
	return append([]gb28181profile.DeviceControl(nil), h.controls...), nil
}

type noopTunnelSender struct{}

func (noopTunnelSender) EnqueueSend(ctx context.Context, packet *transport.Packet) error {
	return nil
}

func TestPacketProcessorFallsBackToDeviceControlPayloadWhenMetaMissing(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	service.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "38.120.2.92", SIPPort: 5060, Transport: "udp", ContactHost: "38.120.2.92", ContactPort: 5060, PreferredTag: "up"})
	service.HandleRegister("31010900002000000002", "38.120.3.138:5060", "38.120.3.138:5060", "udp", time.Hour)
	handler := &stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "req-1", DeviceID: "31010900002000000002", StatusCode: 200, Reason: "OK"}}}
	processor := NewPacketProcessor(service, nil).WithTunnelExecution(handler, noopTunnelSender{})
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: "RequestTransferOpen", RequestID: "req-1", DeviceID: "31010900002000000002", RelatedCode: "mapping-site-resource-8086", Method: "GET", RequestPath: "/video/demo.mp4"}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	packet := &transport.Packet{
		Protocol: transport.ProtocolSIP,
		Codec:    transport.CodecSIP,
		Profile:  transport.ProfileGB28181,
		PeerAddr: "38.120.3.138:5060",
		Headers: map[string][]string{
			"Via":          {"SIP/2.0/UDP 38.120.3.138:5060"},
			"From":         {"<sip:31010900002000000002@38.120.3.138:5060>;tag=down"},
			"To":           {"<sip:31010900002000000001@38.120.2.92:5060>"},
			"Call-ID":      {"mapping-site-resource-8086-get-req-1-xfer-open"},
			"CSeq":         {"1 MESSAGE"},
			"Content-Type": {gb28181profile.ContentType},
		},
		Payload: payload,
		Attrs: map[string]any{
			transport.AttrMessageType: "request",
			transport.AttrMethod:      "MESSAGE",
			transport.AttrRequestURI:  "sip:31010900002000000001@38.120.2.92:5060",
			transport.AttrGB28181:     gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", RequestURI: "sip:31010900002000000001@38.120.2.92:5060"},
		},
	}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if !handler.called {
		t.Fatal("expected fallback control payload to invoke tunnel request handler")
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses) = %d, want 1", len(responses))
	}
	if got := transport.AttrInt(responses[0].Attrs, transport.AttrStatusCode, 0); got != 200 {
		t.Fatalf("response status = %d, want 200", got)
	}
	if got := responses[0].Header(controlAckStageHeader); got != TunnelStageResponseEnd {
		t.Fatalf("control ack stage header = %q, want %q", got, TunnelStageResponseEnd)
	}
	if got := responses[0].Header(controlAckRequestIDHeader); got != "req-1" {
		t.Fatalf("control ack request id header = %q, want req-1", got)
	}
}

type captureTunnelSender struct {
	packets []*transport.Packet
}

func (c *captureTunnelSender) EnqueueSend(ctx context.Context, packet *transport.Packet) error {
	c.packets = append(c.packets, packet.Clone())
	return nil
}

func TestPacketProcessorRegisterChallengeBuildsAuthorizationWhenPeerCredentialsConfigured(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	service.SetLocalNode(LocalNode{NodeID: "upstream-gateway-31010900002000000001", DeviceID: "31010900002000000001", SIPIP: "192.168.137.43", SIPPort: 5060, Transport: "udp", ContactHost: "192.168.137.43", ContactPort: 5060, PreferredTag: "upstream-gateway-31010900002000000001", RegisterAuthRealm: "31010900002000000001"})
	service.UpsertConfiguredPeer(ConfiguredPeer{NodeID: "upstream-gateway-31010900002000000001", DeviceID: "31010900002000000001", RemoteAddr: "192.168.137.43:5060", CallbackAddr: "192.168.137.43:5060", Transport: "udp", RegisterAuthUsername: "31010900002000000002", RegisterAuthPassword: "lab-register-pass", RegisterAuthRealm: "31010900002000000001"})
	sender := &captureTunnelSender{}
	processor := NewPacketProcessor(service, nil).WithTunnelExecution(nil, sender)
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "192.168.137.43:5060", Headers: map[string][]string{
		"From":             {"<sip:31010900002000000001@192.168.137.43:5060>;tag=upstream"},
		"To":               {"<sip:31010900002000000002@192.168.137.43:5060>;tag=downstream"},
		"Call-ID":          {"register-1"},
		"CSeq":             {"3 REGISTER"},
		"WWW-Authenticate": {`Digest realm="31010900002000000001", nonce="abcdef", algorithm=MD5, qop="auth"`},
	}, Attrs: map[string]any{transport.AttrMessageType: "response", transport.AttrMethod: "REGISTER", transport.AttrGB28181: gb28181profile.Meta{MessageType: "response", Method: "REGISTER"}}}
	packet.EnsureInitialized()
	if err := processor.handleRegisterChallengeResponse(context.Background(), packet); err != nil {
		t.Fatalf("handleRegisterChallengeResponse() error = %v", err)
	}
	if len(sender.packets) != 1 {
		t.Fatalf("len(sender.packets) = %d, want 1", len(sender.packets))
	}
	auth := sender.packets[0].Header("Authorization")
	if auth == "" {
		t.Fatal("expected Authorization header to be populated")
	}
	if got := sender.packets[0].Header("Call-ID"); got != "register-1" {
		t.Fatalf("Call-ID = %q, want register-1", got)
	}
}

func TestPacketProcessorInlinesTransferManagementAckIntoSIPResponse(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	service.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "192.168.137.43", SIPPort: 5060, Transport: "udp", ContactHost: "192.168.137.43", ContactPort: 5060, PreferredTag: "up"})
	service.HandleRegister("31010900002000000002", "192.168.137.43:5060", "192.168.137.43:5060", "udp", time.Hour)
	handler := &stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "req-open-1", StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-1"}, {Key: "X-HOS-Transfer-Window-Bytes", Value: "131072"}}}}}
	processor := NewPacketProcessor(service, nil).WithTunnelExecution(handler, noopTunnelSender{})
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: "RequestTransferOpen", RequestID: "req-open-1", DeviceID: "31010900002000000002", RelatedCode: "map-1", Method: "GET", RequestPath: "/"}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "192.168.137.43:5060", Headers: map[string][]string{
		"Via":          {"SIP/2.0/UDP 192.168.137.43:5060"},
		"From":         {"<sip:31010900002000000002@192.168.137.43:5060>;tag=down"},
		"To":           {"<sip:31010900002000000001@192.168.137.43:5060>"},
		"Call-ID":      {"req-open-1"},
		"CSeq":         {"1 MESSAGE"},
		"Content-Type": {gb28181profile.ContentType},
	}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrRequestURI: "sip:31010900002000000001@192.168.137.43:5060", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", RequestURI: "sip:31010900002000000001@192.168.137.43:5060"}}}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses) = %d, want 1", len(responses))
	}
	if got := responses[0].Header(controlAckStageHeader); got != TunnelStageResponseEnd {
		t.Fatalf("control ack stage header = %q", got)
	}
	if got := responses[0].Header("X-HOS-Transfer-Session-ID"); got != "sess-1" {
		t.Fatalf("transfer session header = %q", got)
	}
}

func TestPacketProcessorControlOnlyTransferAckSuppressesExtraResponsePackets(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	service.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "192.168.137.43", SIPPort: 5060, Transport: "udp", ContactHost: "192.168.137.43", ContactPort: 5060, PreferredTag: "up"})
	service.HandleRegister("31010900002000000002", "192.168.137.43:5060", "192.168.137.43:5060", "udp", time.Hour)
	handler := &stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{
		{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "req-open-extra", StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-inline"}}},
		{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseChunk, RequestID: "req-open-extra", ChunkIndex: 0, ChunkTotal: 1, BodyBase64: "QUJD", ContentLength: 3, BodyLength: 3},
	}}
	processor := NewPacketProcessor(service, nil).WithTunnelExecution(handler, noopTunnelSender{})
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: "RequestTransferOpen", RequestID: "req-open-extra", DeviceID: "31010900002000000002", RelatedCode: "map-1", Method: "GET", RequestPath: "/"}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "192.168.137.43:5060", Headers: map[string][]string{
		"Via":          {"SIP/2.0/UDP 192.168.137.43:5060"},
		"From":         {"<sip:31010900002000000002@192.168.137.43:5060>;tag=down"},
		"To":           {"<sip:31010900002000000001@192.168.137.43:5060>"},
		"Call-ID":      {"req-open-extra"},
		"CSeq":         {"1 MESSAGE"},
		"Content-Type": {gb28181profile.ContentType},
	}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrRequestURI: "sip:31010900002000000001@192.168.137.43:5060", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", RequestURI: "sip:31010900002000000001@192.168.137.43:5060"}}}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses) = %d, want 1", len(responses))
	}
	if got := responses[0].Header(controlAckStageHeader); got != TunnelStageResponseEnd {
		t.Fatalf("control ack stage header = %q", got)
	}
	if got := responses[0].Header("X-HOS-Transfer-Session-ID"); got != "sess-inline" {
		t.Fatalf("transfer session header = %q", got)
	}
}

func TestPacketProcessorSynthesizesControlFromSIPAckResponse(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	ch, release, err := service.RegisterResponseWaiter("req-open-2")
	if err != nil {
		t.Fatalf("RegisterResponseWaiter() error = %v", err)
	}
	defer release()
	processor := NewPacketProcessor(service, nil)
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "192.168.137.1:5060", Headers: map[string][]string{
		"Call-ID":                     {"req-open-2"},
		"CSeq":                        {"1 MESSAGE"},
		controlAckMarkerHeader:        {"1"},
		controlAckStageHeader:         {TunnelStageResponseEnd},
		controlAckRequestIDHeader:     {"req-open-2"},
		controlAckStatusCodeHeader:    {"200"},
		"X-HOS-Transfer-Session-ID":   {"sess-2"},
		"X-HOS-Transfer-Window-Bytes": {"131072"},
	}, Attrs: map[string]any{transport.AttrMessageType: "response", transport.AttrMethod: "MESSAGE", transport.AttrStatusCode: 200, transport.AttrGB28181: gb28181profile.Meta{MessageType: "response", Method: "MESSAGE", StatusCode: 200}}}
	packet.EnsureInitialized()
	if _, err := processor.Handle(context.Background(), packet); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	select {
	case control := <-ch:
		if control.RequestID != "req-open-2" || control.TunnelStage != TunnelStageResponseEnd {
			t.Fatalf("unexpected control: %+v", control)
		}
		if got := getHeaderValue(control.Headers, "X-HOS-Transfer-Session-ID"); got != "sess-2" {
			t.Fatalf("transfer session id = %q", got)
		}
	default:
		t.Fatal("expected synthesized response control to be delivered")
	}
}

func TestPacketProcessorTreatsCompactTransferRequestAsDeviceControl(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	proc := NewPacketProcessor(svc, nil).WithTunnelExecution(&stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, StatusCode: 200}}}, noopTunnelSender{})
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.0.0.20:5060", Headers: map[string][]string{"Via": {"SIP/2.0/UDP 10.0.0.20:5060"}, "From": {"<sip:34020000001320000001@10.0.0.20>;tag=down"}, "To": {"<sip:34020000002000000001@10.0.0.1>"}, "Call-ID": {"mapping-site-resource-8086-get-req-1-xfer-open"}, "CSeq": {"1 MESSAGE"}, controlStageHeader: {"RequestTransferOpen"}, controlMethodHeader: {"GET"}, controlRequestPathHeader: {"/video/demo.mp4"}, controlRelatedCodeHeader: {"map-1"}}, Payload: []byte("<Control><CmdType>DeviceControl</CmdType></Control>"), Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", CmdType: "Keepalive"}}}
	responses, err := proc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) == 0 {
		t.Fatal("expected SIP 200 response")
	}
}

func TestSynthesizeControlAckFromSIPResponseRequiresExplicitAckMarker(t *testing.T) {
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, Headers: map[string][]string{"Call-ID": {"exp-lan-secure-http-16888-get-1774754120435232300-2-xfer-open"}, "CSeq": {"1 MESSAGE"}, controlAckStageHeader: {TunnelStageResponseEnd}, controlAckRequestIDHeader: {"exp-lan-secure-http-16888-get-1774754120435232300-2-xfer-open"}, controlAckStatusCodeHeader: {"200"}}, Attrs: map[string]any{transport.AttrMessageType: "response", transport.AttrMethod: "MESSAGE", transport.AttrStatusCode: 200}}
	if control, ok := synthesizeControlAckFromSIPResponse(packet); ok {
		t.Fatalf("expected generic SIP 200 without ack marker to be ignored, got %+v", control)
	}
}

func TestPacketProcessorDoesNotWakeWaiterFromGenericSIPSuccessResponse(t *testing.T) {
	service := NewService(DefaultServiceConfig(), nil)
	ch, release, err := service.RegisterResponseWaiter("req-open-generic")
	if err != nil {
		t.Fatalf("RegisterResponseWaiter() error = %v", err)
	}
	defer release()
	processor := NewPacketProcessor(service, nil)
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "192.168.137.1:5060", Headers: map[string][]string{
		"Call-ID":                  {"req-open-generic"},
		"CSeq":                     {"1 MESSAGE"},
		controlAckStageHeader:      {TunnelStageResponseEnd},
		controlAckRequestIDHeader:  {"req-open-generic"},
		controlAckStatusCodeHeader: {"200"},
	}, Attrs: map[string]any{transport.AttrMessageType: "response", transport.AttrMethod: "MESSAGE", transport.AttrStatusCode: 200, transport.AttrGB28181: gb28181profile.Meta{MessageType: "response", Method: "MESSAGE", StatusCode: 200}}}
	packet.EnsureInitialized()
	if _, err := processor.Handle(context.Background(), packet); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	select {
	case control := <-ch:
		t.Fatalf("expected waiter to stay blocked for generic SIP success, got %+v", control)
	default:
	}
}
