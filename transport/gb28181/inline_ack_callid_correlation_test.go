package gb28181

import (
	"context"
	"net/http"
	"testing"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestMessageResponseCorrelatesInlineAckByCallID(t *testing.T) {
	upSvc := NewService(DefaultServiceConfig(), nil)
	upSvc.SetLocalNode(LocalNode{NodeID: "up", DeviceID: "31010900002000000001", SIPIP: "127.0.0.1", SIPPort: 5060, Transport: "udp", ContactHost: "127.0.0.1", ContactPort: 5060, PreferredTag: "up"})
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "127.0.0.1:25060", CallbackAddr: "127.0.0.1:25060", Transport: "udp"}
	requestID := "req-callid-correlation-xfer-open"
	waiter, release, err := upSvc.RegisterResponseWaiter(requestID)
	if err != nil {
		t.Fatalf("RegisterResponseWaiter() error = %v", err)
	}
	defer release()
	req, err := upSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: requestID, DeviceID: peer.DeviceID, RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: "RequestTransferOpen", RequestPath: "/download/random", RawQuery: "bytes=26"})
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	resp, err := transport.BuildSIPResponsePacket(req, 200, "OK")
	if err != nil {
		t.Fatalf("BuildSIPResponsePacket() error = %v", err)
	}
	resp.Headers["X-HOS-Transfer-Session-ID"] = []string{"sess-corr"}
	resp.Headers["X-HOS-Transfer-Total-Length"] = []string{"26"}
	proc := NewPacketProcessor(upSvc, nil)
	if _, err := proc.Handle(context.Background(), resp); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	select {
	case control := <-waiter:
		if control.RequestID != requestID {
			t.Fatalf("control.RequestID=%q, want %q", control.RequestID, requestID)
		}
		if control.TunnelStage != TunnelStageResponseEnd {
			t.Fatalf("control.TunnelStage=%q", control.TunnelStage)
		}
		if got := controlHeaderValue(control, "X-HOS-Transfer-Total-Length"); got != "26" {
			t.Fatalf("transfer total length=%q", got)
		}
	default:
		t.Fatal("expected waiter to be completed by call-id correlation fallback")
	}
}
