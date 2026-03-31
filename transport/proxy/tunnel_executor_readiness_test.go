package proxy

import (
	"context"
	"net/http"
	"testing"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func TestWaitPeerReadyWaitsForCatalogPublication(t *testing.T) {
	svc := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	svc.HandleRegister("34020000001320000001", "10.0.0.20:5060", "10.0.0.20:5060", "udp", time.Hour)
	exec := NewGB28181TunnelExecutor(svc, nil, nil)
	prepared := &PreparedRequest{RequestID: "req-1", Method: http.MethodGet, RequestTimeout: 12 * time.Second, PendingWindow: 12 * time.Second, Mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", ResourceCode: "resource.map-1", ResponseMode: "auto"}}
	go func() {
		time.Sleep(120 * time.Millisecond)
		svc.UpsertRemoteCatalogResource("34020000001320000001", gb28181profile.CatalogDevice{DeviceID: "resource.map-1", Name: "camera-1"})
	}()
	start := time.Now()
	peer, ok := exec.waitPeerReady(context.Background(), prepared)
	if !ok {
		t.Fatal("expected peer readiness after catalog publication")
	}
	if peer.DeviceID != "34020000001320000001" {
		t.Fatalf("peer.DeviceID = %q", peer.DeviceID)
	}
	if time.Since(start) < 100*time.Millisecond {
		t.Fatalf("waitPeerReady returned before catalog publication")
	}
}

func TestTunnelCatalogReadyWaitTimeoutKeepsWarmupBounded(t *testing.T) {
	prepared := &PreparedRequest{RequestTimeout: 30 * time.Second, PendingWindow: 31500 * time.Millisecond}
	got := tunnelCatalogReadyWaitTimeout(prepared)
	if got < 3*time.Second {
		t.Fatalf("warmup timeout too short: %v", got)
	}
	if got > 20*time.Second {
		t.Fatalf("warmup timeout too large: %v", got)
	}
}

func TestShouldWaitCatalogReadinessRequiresResourceCodeAndGet(t *testing.T) {
	if shouldWaitCatalogReadiness(&PreparedRequest{Method: http.MethodPost, Mapping: Mapping{ResourceCode: "resource.x"}}) {
		t.Fatal("did not expect POST to wait for catalog readiness")
	}
	if shouldWaitCatalogReadiness(&PreparedRequest{Method: http.MethodGet, Mapping: Mapping{}}) {
		t.Fatal("did not expect empty resource code to wait for catalog readiness")
	}
	if !shouldWaitCatalogReadiness(&PreparedRequest{Method: http.MethodGet, Mapping: Mapping{ResourceCode: "resource.x", ResponseMode: "auto"}}) {
		t.Fatal("expected GET with resource code to wait for catalog readiness")
	}
}
