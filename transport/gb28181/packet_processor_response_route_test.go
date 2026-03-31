package gb28181

import (
	"context"
	"strings"
	"testing"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type stubErrorTunnelRequestHandler struct{ err error }

func (h *stubErrorTunnelRequestHandler) HandleTunnelRequest(ctx context.Context, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	return nil, h.err
}

func TestPacketProcessorBuildTunnelPacketsUsesInboundRouteWhenPeerUnavailable(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.SetLocalNode(LocalNode{NodeID: "downstream", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	proc := NewPacketProcessor(svc, nil)
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.196.57.191:5060", Transport: "udp", Headers: map[string][]string{"From": {"<sip:31010900002000000001@10.196.57.191>;tag=up"}, "To": {"<sip:31010900002000000002@10.196.57.191>"}, "Contact": {"<sip:31010900002000000001@10.196.57.191:5060>"}}}
	controls := []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "exp-lan-secure-http-16888-get-1-xfer-open", StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-1"}}}}
	packets, err := proc.buildTunnelPackets(packet, "31010900002000000001", controls)
	if err != nil {
		t.Fatalf("buildTunnelPackets() error = %v", err)
	}
	if len(packets) != 1 {
		t.Fatalf("len(packets)=%d, want 1", len(packets))
	}
	if got := packets[0].PeerAddr; got != "10.196.57.191:5060" {
		t.Fatalf("reply peer addr=%q", got)
	}
}

func TestPacketProcessorControlOnlyRequestDoesNotTerminateOnPeerUnavailable(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.SetLocalNode(LocalNode{NodeID: "downstream", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	handler := &stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "exp-lan-secure-http-16888-get-2-xfer-open", StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-inline"}, {Key: "X-HOS-Transfer-Window-Bytes", Value: "131072"}}}}}
	proc := NewPacketProcessor(svc, nil).WithTunnelExecution(handler, noopTunnelSender{})
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: "RequestTransferOpen", RequestID: "exp-lan-secure-http-16888-get-2-xfer-open", DeviceID: "31010900002000000001", Method: "GET", RequestPath: "/1.pcapng"}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("Marshal() error=%v", err)
	}
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.196.57.191:5060", Transport: "udp", Headers: map[string][]string{"Via": {"SIP/2.0/UDP 10.196.57.191:5060"}, "From": {"<sip:31010900002000000001@10.196.57.191>;tag=up"}, "To": {"<sip:31010900002000000002@10.196.57.191>"}, "Call-ID": {"xo-test-1"}, "CSeq": {"1 MESSAGE"}, "Content-Type": {gb28181profile.ContentType}, "Contact": {"<sip:31010900002000000001@10.196.57.191:5060>"}}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrRequestURI: "sip:31010900002000000002@10.196.57.191", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", RequestURI: "sip:31010900002000000002@10.196.57.191"}}}
	packet.EnsureInitialized()
	responses, err := proc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error=%v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses)=%d, want 1", len(responses))
	}
	if got := responses[0].Header(controlAckStatusCodeHeader); got != "200" {
		t.Fatalf("control ack status=%q", got)
	}
}

func TestPacketProcessorControlOnlyHandlerErrorReturnsInlineErrorAck(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.SetLocalNode(LocalNode{NodeID: "downstream", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	proc := NewPacketProcessor(svc, nil).WithTunnelExecution(&stubErrorTunnelRequestHandler{err: context.DeadlineExceeded}, noopTunnelSender{})
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: "RequestTransferOpen", RequestID: "exp-lan-secure-http-16888-get-3-xfer-open", DeviceID: "31010900002000000001", Method: "GET", RequestPath: "/favicon.ico"}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("Marshal() error=%v", err)
	}
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.196.57.191:5060", Transport: "udp", Headers: map[string][]string{"Via": {"SIP/2.0/UDP 10.196.57.191:5060"}, "From": {"<sip:31010900002000000001@10.196.57.191>;tag=up"}, "To": {"<sip:31010900002000000002@10.196.57.191>"}, "Call-ID": {"xo-test-err"}, "CSeq": {"1 MESSAGE"}, "Content-Type": {gb28181profile.ContentType}, "Contact": {"<sip:31010900002000000001@10.196.57.191:5060>"}}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrRequestURI: "sip:31010900002000000002@10.196.57.191", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", RequestURI: "sip:31010900002000000002@10.196.57.191"}}}
	packet.EnsureInitialized()
	responses, err := proc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error=%v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses)=%d, want 1", len(responses))
	}
	if got := responses[0].Header(controlAckStatusCodeHeader); got != "503" {
		t.Fatalf("control ack status=%q", got)
	}
	if reason := responses[0].Header(controlReasonHeader); !strings.Contains(strings.ToLower(reason), "deadline") {
		t.Fatalf("reason=%q", reason)
	}
}
