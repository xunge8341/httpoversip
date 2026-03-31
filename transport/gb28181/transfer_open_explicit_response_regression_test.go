package gb28181

import (
	"context"
	"net/http"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestControlOnlyTransferOpenStaysInlineAndDoesNotForkExplicitTunnelResponse(t *testing.T) {
	upSvc, _, downProc := newPacketProcessorChain()
	peer := PeerState{DeviceID: "31010900002000000001", RemoteAddr: "10.196.57.191:5060", CallbackAddr: "10.196.57.191:5060", Transport: "udp"}
	packet, err := upSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-open-inline-only", DeviceID: peer.DeviceID, RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: "RequestTransferOpen", RequestPath: "/download/random"})
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	responses, err := downProc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("expected single SIP response only, got %d packets", len(responses))
	}
	if got := responses[0].Header(controlAckStageHeader); got != TunnelStageResponseEnd {
		t.Fatalf("inline ack stage = %q, want %q", got, TunnelStageResponseEnd)
	}
	if got := responses[0].Header("X-HOS-Transfer-Session-ID"); got == "" {
		t.Fatalf("expected promoted transfer session header on inline ack")
	}
	if got := responses[0].Header("X-HOS-Transfer-Total-Length"); got == "" {
		t.Fatalf("expected promoted transfer total length on inline ack")
	}
}
