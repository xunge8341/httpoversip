package gb28181

import (
	"log/slog"
	"testing"
	"time"
)

func TestFindPeerRequiresFreshRegistrationOrKeepalive(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), slog.Default())
	now := time.Now().UTC()
	svc.mu.Lock()
	svc.peers["dev-1"] = &PeerState{DeviceID: "dev-1", LastRegisterAt: now.Add(-10 * time.Second), RegisterExpiresAt: now.Add(time.Minute)}
	svc.mu.Unlock()
	if _, ok := svc.FindPeer("dev-1"); !ok {
		t.Fatal("expected recently registered peer to be available")
	}

	svc.mu.Lock()
	svc.peers["dev-2"] = &PeerState{DeviceID: "dev-2", LastRegisterAt: now.Add(-2 * time.Minute), RegisterExpiresAt: now.Add(time.Hour)}
	svc.mu.Unlock()
	if _, ok := svc.FindPeer("dev-2"); ok {
		t.Fatal("expected stale peer without keepalive to be unavailable")
	}

	svc.mu.Lock()
	svc.peers["dev-3"] = &PeerState{DeviceID: "dev-3", LastRegisterAt: now.Add(-2 * time.Minute), RegisterExpiresAt: now.Add(time.Hour), LastKeepaliveAt: now.Add(-10 * time.Second), LastKeepaliveStatus: "OK"}
	svc.mu.Unlock()
	if _, ok := svc.FindPeer("dev-3"); !ok {
		t.Fatal("expected fresh keepalive peer to be available")
	}
}

func TestResolvePeerForTunnelAcceptsRecentlyRegisteredPeerWithoutKeepalive(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), slog.Default())
	now := time.Now().UTC()
	svc.mu.Lock()
	svc.peers["dev-tunnel"] = &PeerState{DeviceID: "dev-tunnel", LastRegisterAt: now.Add(-20 * time.Second), RegisterExpiresAt: now.Add(time.Hour), RemoteAddr: "10.0.0.9:5060", CallbackAddr: "10.0.0.9:5060", Transport: "udp"}
	svc.mu.Unlock()
	if _, ok := svc.ResolvePeerForTunnel("dev-tunnel"); !ok {
		t.Fatal("expected ResolvePeerForTunnel to accept recently registered peer")
	}
}

func TestResolvePeerForTunnelBackfillsConfiguredAddr(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), slog.Default())
	now := time.Now().UTC()
	svc.mu.Lock()
	svc.peers["dev-config"] = &PeerState{DeviceID: "dev-config", LastRegisterAt: now.Add(-5 * time.Second), RegisterExpiresAt: now.Add(time.Hour), Transport: "udp"}
	svc.configuredPeers["dev-config"] = ConfiguredPeer{DeviceID: "dev-config", RemoteAddr: "10.1.1.7:5060", CallbackAddr: "10.1.1.7:5060", Transport: "udp"}
	svc.mu.Unlock()
	peer, ok := svc.ResolvePeerForTunnel("dev-config")
	if !ok {
		t.Fatal("expected ResolvePeerForTunnel to backfill configured addr")
	}
	if peer.RemoteAddr == "" || peer.CallbackAddr == "" {
		t.Fatal("expected resolved peer addresses to be populated")
	}
}
