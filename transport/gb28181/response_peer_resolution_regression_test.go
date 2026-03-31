package gb28181

import (
	"testing"

	"httpoversip/transport"
)

func TestResolveResponsePeerDeviceIDPrefersNonLocalConfiguredPeer(t *testing.T) {
	svc := NewService(Config{
		LocalNode: LocalNode{DeviceID: "31010900002000000001", NodeID: "upstream-gateway-31010900002000000001"},
		ConfiguredPeers: []ConfiguredPeer{
			{DeviceID: "31010900002000000002", RemoteAddr: "127.0.0.1:25060", CallbackAddr: "127.0.0.1:25060", Transport: "udp"},
		},
	}, nil)
	p := NewPacketProcessor(svc, nil)
	pkt := &transport.Packet{
		PeerAddr: "127.0.0.1:25060",
		Headers: map[string][]string{
			"From": {`<sip:31010900002000000001@127.0.0.1>;tag=upstream`},
			"To":   {`<sip:31010900002000000001@127.0.0.1>;tag=resp`},
		},
	}
	got := p.resolveResponsePeerDeviceID(pkt)
	if got != "31010900002000000002" {
		t.Fatalf("resolveResponsePeerDeviceID() = %q, want downstream peer id", got)
	}
}

func TestResolvePeerForTunnelFallsBackToConfiguredPeer(t *testing.T) {
	svc := NewService(Config{
		ConfiguredPeers: []ConfiguredPeer{
			{DeviceID: "dev-2", RemoteAddr: "127.0.0.1:25060", CallbackAddr: "127.0.0.1:25060", Transport: "udp"},
		},
	}, nil)
	peer, ok := svc.ResolvePeerForTunnel("dev-2")
	if !ok {
		t.Fatalf("ResolvePeerForTunnel() expected configured fallback")
	}
	if peer.DeviceID != "dev-2" || peer.RemoteAddr != "127.0.0.1:25060" {
		t.Fatalf("unexpected peer: %+v", peer)
	}
}
