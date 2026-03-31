package gb28181

import (
	"testing"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestBuildTunnelPacketCarriesConfiguredAuthToken(t *testing.T) {
	svc := NewService(ServiceConfig{AuthToken: "lab-sec-token"}, nil)
	svc.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "192.168.137.43", SIPPort: 5060, Transport: "udp", ContactHost: "192.168.137.43", ContactPort: 5060, PreferredTag: "upstream-ga"})
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "192.168.137.1:5060", CallbackAddr: "192.168.137.1:5060", Transport: "udp"}
	packet, err := svc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageRequest, RequestID: "req-auth-1", Method: "GET", RequestPath: "/disk/file.mp4"})
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	if got := transport.AttrString(packet.Attrs, transport.AttrAuthToken); got != "lab-sec-token" {
		t.Fatalf("auth token attr = %q, want %q", got, "lab-sec-token")
	}
	if got := packet.Header("Authorization"); got != "lab-sec-token" {
		t.Fatalf("Authorization header = %q, want %q", got, "lab-sec-token")
	}
}

func TestBuildTunnelPacketOmitsAuthTokenWhenUnconfigured(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "192.168.137.43", SIPPort: 5060, Transport: "udp", ContactHost: "192.168.137.43", ContactPort: 5060, PreferredTag: "upstream-ga"})
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "192.168.137.1:5060", CallbackAddr: "192.168.137.1:5060", Transport: "udp"}
	packet, err := svc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageRequest, RequestID: "req-auth-2", Method: "GET", RequestPath: "/disk/file.mp4"})
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	if got := transport.AttrString(packet.Attrs, transport.AttrAuthToken); got != "" {
		t.Fatalf("expected auth token attr to be omitted when unconfigured, got %q", got)
	}
	if got := packet.Header("Authorization"); got != "" {
		t.Fatalf("expected Authorization header to be omitted when unconfigured, got %q", got)
	}
}
