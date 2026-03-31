package gb28181

import (
	"context"
	"testing"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestBuildTunnelPacketCompactsTransferManagementResponseOnWire(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.AuthToken = "lab-sec-boundary-token-10-196-57-191"
	svc := NewService(cfg, nil)
	svc.SetLocalNode(LocalNode{NodeID: "down", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	peer := PeerState{DeviceID: "31010900002000000001", RemoteAddr: "10.196.57.191:5060", CallbackAddr: "10.196.57.191:5060", Transport: "udp"}
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "exp-lan-secure-http-16888-get-1774770452804290700-2-xfer-open", StatusCode: 200, Reason: "200 OK", Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-1"}, {Key: "X-HOS-Transfer-Total-Length", Value: "26"}, {Key: "X-HOS-Transfer-Window-Bytes", Value: "131072"}}}
	packet, err := svc.BuildTunnelPacket(peer, control)
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	if got := len(packet.Payload); got != 0 {
		t.Fatalf("expected compact management response payload to be empty, got %d bytes", got)
	}
	if got := packet.Header("Content-Type"); got != "" {
		t.Fatalf("expected compact management response Content-Type to be empty, got %q", got)
	}
	if got := packet.Header(controlStatusCodeHeader); got != "200" {
		t.Fatalf("expected status header 200, got %q", got)
	}
	if got := packet.Header("X-HOS-Transfer-Session-ID"); got != "sess-1" {
		t.Fatalf("expected promoted transfer session id header, got %q", got)
	}
	if got := packet.Header("X-HOS-Transfer-Total-Length"); got != "26" {
		t.Fatalf("expected promoted transfer total length header, got %q", got)
	}
	registry := transport.NewDefaultCodecRegistry()
	codec, ok := registry.Lookup(string(packet.Codec))
	if !ok {
		t.Fatalf("codec %s not found", packet.Codec)
	}
	raw, err := codec.Encode(transport.NewPacketEnvelopeMapper().ToEnvelope(packet))
	if err != nil {
		t.Fatalf("codec.Encode() error = %v", err)
	}
	budget := 1500 - 28 - 256
	if got := len(raw); got > budget {
		t.Fatalf("compact management response exceeds secure-boundary budget: size=%d budget=%d", got, budget)
	}
}

func TestPacketProcessorConsumesCompactTransferManagementResponseMessage(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.AuthToken = "lab-sec-boundary-token-10-196-57-191"
	upSvc := NewService(cfg, nil)
	upSvc.SetLocalNode(LocalNode{NodeID: "up", DeviceID: "31010900002000000001", SIPIP: "10.196.57.191", SIPPort: 5060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 5060, PreferredTag: "up"})
	waiter, release, err := upSvc.RegisterResponseWaiter("exp-lan-secure-http-16888-get-1774770452804290700-2-xfer-open")
	if err != nil {
		t.Fatalf("RegisterResponseWaiter() error = %v", err)
	}
	defer release()
	downSvc := NewService(cfg, nil)
	downSvc.SetLocalNode(LocalNode{NodeID: "down", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	peer := PeerState{DeviceID: "31010900002000000001", RemoteAddr: "10.196.57.191:5060", CallbackAddr: "10.196.57.191:5060", Transport: "udp"}
	packet, err := downSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "exp-lan-secure-http-16888-get-1774770452804290700-2-xfer-open", StatusCode: 200, Reason: "200 OK", Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-compact"}, {Key: "X-HOS-Transfer-Total-Length", Value: "26"}, {Key: "X-HOS-Transfer-Window-Bytes", Value: "131072"}}})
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
		if control.StatusCode != 200 {
			t.Fatalf("control.StatusCode = %d, want 200", control.StatusCode)
		}
		foundSession := false
		foundTotal := false
		for _, header := range control.Headers {
			if header.Key == "X-HOS-Transfer-Session-ID" && header.Value == "sess-compact" {
				foundSession = true
			}
			if header.Key == "X-HOS-Transfer-Total-Length" && header.Value == "26" {
				foundTotal = true
			}
		}
		if !foundSession || !foundTotal {
			t.Fatalf("expected promoted transfer headers in delivered control: %+v", control.Headers)
		}
	default:
		t.Fatal("expected compact management response to complete waiter")
	}
}

func TestBuildTunnelPacketsRejectsExplicitControlOnlyTransferResponse(t *testing.T) {
	upSvc, _, _ := newPacketProcessorChain()
	proc := NewPacketProcessor(upSvc, nil)
	packet := &transport.Packet{PeerAddr: "10.196.57.191:5060", Transport: "udp", Headers: map[string][]string{"From": {"<sip:31010900002000000001@10.196.57.191>;tag=up"}, "To": {"<sip:31010900002000000002@10.196.57.191>"}, "Contact": {"<sip:31010900002000000001@10.196.57.191:5060>"}}}
	controls := []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "exp-lan-secure-http-16888-get-1-xfer-open", StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-1"}, {Key: "X-HOS-Transfer-Total-Length", Value: "26"}}}}
	if _, err := proc.buildTunnelPackets(packet, "31010900002000000002", controls); err == nil {
		t.Fatal("expected explicit control-only transfer response to be rejected")
	}
}
