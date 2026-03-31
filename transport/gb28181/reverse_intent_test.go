package gb28181

import (
	"context"
	"testing"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type senderStub struct{ packets []*transport.Packet }

func (s *senderStub) EnqueueSend(_ context.Context, packet *transport.Packet) error {
	s.packets = append(s.packets, packet)
	return nil
}

func TestPacketProcessorAutoInvitesOnReverseIntentNotify(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "34020000002000000001", SIPIP: "10.0.0.1", SIPPort: 5060, Transport: "udp", ContactHost: "10.0.0.1", ContactPort: 5060, PreferredTag: "up"})
	svc.HandleRegister("34020000001320000001", "10.0.0.20:5060", "10.0.0.20:5060", "udp", time.Hour)
	sender := &senderStub{}
	processor := NewPacketProcessor(svc, nil).WithTunnelExecution(nil, sender)
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageRequestIntentNotify, RequestID: "req-1", IntentID: "intent-1", RelatedCode: "RES001", DeviceID: "34020000001320000001", Method: "POST", RequestPath: "/upload", PendingWindowMS: 5000}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("marshal control: %v", err)
	}
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.0.0.20:5060", Headers: map[string][]string{"Via": {"SIP/2.0/UDP 10.0.0.20:5060"}, "From": {"<sip:34020000001320000001@10.0.0.20>;tag=down"}, "To": {"<sip:34020000002000000001@10.0.0.1>"}, "Call-ID": {"call-intent"}, "CSeq": {"1 MESSAGE"}}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", CmdType: "DeviceControl"}}}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("expected only 200 OK response, got %d packets", len(responses))
	}
	if got := transport.AttrInt(responses[0].Attrs, transport.AttrStatusCode, 0); got != 200 {
		t.Fatalf("response status = %d, want 200", got)
	}
	if len(sender.packets) != 1 {
		t.Fatalf("expected reverse invite packet, got %d", len(sender.packets))
	}
	invite := sender.packets[0]
	if got := methodFromCSeq(invite.Header("CSeq")); got != "INVITE" {
		t.Fatalf("invite method = %q, want INVITE", got)
	}
	invCtrl, err := gb28181profile.ParseDeviceControl(invite.Payload)
	if err != nil {
		t.Fatalf("parse invite control: %v", err)
	}
	if invCtrl.TunnelStage != TunnelStageRequestIntentPull {
		t.Fatalf("invite stage = %q", invCtrl.TunnelStage)
	}
	if invCtrl.RelatedCode != "RES001" {
		t.Fatalf("invite related_code = %q", invCtrl.RelatedCode)
	}
	intents := svc.SnapshotReverseProxyIntents()
	if len(intents) != 1 || intents[0].InviteStatus != "invite_sent" {
		t.Fatalf("unexpected intent snapshot: %+v", intents)
	}
}

func TestPacketProcessorServesPendingReverseRequestOnIntentPull(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.SetLocalNode(LocalNode{NodeID: "downstream", DeviceID: "34020000001320000001", SIPIP: "10.0.0.20", SIPPort: 5060, Transport: "udp", ContactHost: "10.0.0.20", ContactPort: 5060, PreferredTag: "down"})
	svc.HandleRegister("34020000002000000001", "10.0.0.1:5060", "10.0.0.1:5060", "udp", time.Hour)
	svc.StorePendingReverseRequest(PendingReverseRequest{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000002000000001", ResourceCode: "RES001", Controls: []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageRequest, RequestID: "req-1", IntentID: "intent-1", RelatedCode: "resource.RES001", Method: "POST", RequestPath: "/push", BodyContentType: "application/json", BodyBase64: "e30="}}})
	processor := NewPacketProcessor(svc, nil)
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageRequestIntentPull, RequestID: "req-1", IntentID: "intent-1", RelatedCode: "RES001", DeviceID: "34020000001320000001", Method: "POST", RequestPath: "/push"}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("marshal control: %v", err)
	}
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.0.0.1:5060", Headers: map[string][]string{"Via": {"SIP/2.0/UDP 10.0.0.1:5060"}, "From": {"<sip:34020000002000000001@10.0.0.1>;tag=up"}, "To": {"<sip:34020000001320000001@10.0.0.20>"}, "Call-ID": {"call-pull"}, "CSeq": {"1 INVITE"}}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "INVITE", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "INVITE", CmdType: "DeviceControl"}}}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 2 {
		t.Fatalf("expected 200 OK plus replay request packet, got %d", len(responses))
	}
	replayed, err := gb28181profile.ParseDeviceControl(responses[1].Payload)
	if err != nil {
		t.Fatalf("parse replayed control: %v", err)
	}
	if replayed.RelatedCode != "resource.RES001" {
		t.Fatalf("replayed related_code = %q", replayed.RelatedCode)
	}
	if replayed.TunnelStage != TunnelStageRequest {
		t.Fatalf("replayed stage = %q", replayed.TunnelStage)
	}
	pending, ok := svc.FindPendingReverseRequest("intent-1", "req-1")
	if !ok || pending.PulledCount != 1 {
		t.Fatalf("unexpected pending reverse request snapshot: %+v ok=%v", pending, ok)
	}
}
