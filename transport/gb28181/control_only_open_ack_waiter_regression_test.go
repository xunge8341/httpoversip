package gb28181

import (
	"context"
	"testing"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestCompactTransferOpenAckResponseEndCompletesWaiterWithTotalLength(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.AuthToken = "lab-sec-boundary-token-10-196-57-191"

	upSvc := NewService(cfg, nil)
	upSvc.SetLocalNode(LocalNode{NodeID: "up", DeviceID: "31010900002000000001", SIPIP: "127.0.0.1", SIPPort: 5060, Transport: "udp", ContactHost: "127.0.0.1", ContactPort: 5060, PreferredTag: "up"})
	waiter, release, err := upSvc.RegisterResponseWaiter("req-open-compact-end")
	if err != nil {
		t.Fatalf("RegisterResponseWaiter() error = %v", err)
	}
	defer release()

	downSvc := NewService(cfg, nil)
	downSvc.SetLocalNode(LocalNode{NodeID: "down", DeviceID: "31010900002000000002", SIPIP: "127.0.0.1", SIPPort: 25060, Transport: "udp", ContactHost: "127.0.0.1", ContactPort: 25060, PreferredTag: "down"})
	peer := PeerState{DeviceID: "31010900002000000001", RemoteAddr: "127.0.0.1:5060", CallbackAddr: "127.0.0.1:5060", Transport: "udp"}

	packet, err := downSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{
		CmdType:     "DeviceControl",
		TunnelStage: TunnelStageResponseEnd,
		RequestID:   "req-open-compact-end",
		StatusCode:  200,
		Reason:      "200 OK",
		Headers: []gb28181profile.HeaderKV{
			{Key: "X-HOS-Transfer-Session-ID", Value: "sess-compact"},
			{Key: "X-HOS-Transfer-Total-Length", Value: "26"},
			{Key: "X-HOS-Transfer-Window-Bytes", Value: "131072"},
			{Key: "X-HOS-Transfer-Delivery-Family", Value: "rtp"},
			{Key: "X-HOS-RTP-Transfer-ID", Value: "ts-compact"},
			{Key: "X-HOS-RTP-Payload-Bytes", Value: "1200"},
			{Key: "X-HOS-RTP-Profile", Value: "file-v1"},
		},
	})
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}

	processor := NewPacketProcessor(upSvc, nil)
	if _, err := processor.Handle(context.Background(), packet); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}

	select {
	case control := <-waiter:
		if control.TunnelStage != TunnelStageResponseEnd {
			t.Fatalf("control.TunnelStage = %q, want %q", control.TunnelStage, TunnelStageResponseEnd)
		}
		foundTotal := false
		for _, h := range control.Headers {
			if h.Key == "X-HOS-Transfer-Total-Length" && h.Value == "26" {
				foundTotal = true
			}
		}
		if !foundTotal {
			t.Fatalf("expected total length header in delivered control: %+v", control.Headers)
		}
	default:
		t.Fatal("expected compact response to complete waiter")
	}

	_ = transport.ProtocolSIP
}
