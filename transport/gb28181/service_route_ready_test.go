package gb28181

import (
	"testing"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestServiceIsPeerResponseRouteReadyRequiresCatalogForResourceBoundRequests(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.HandleRegister("34020000001320000001", "10.0.0.20:5060", "10.0.0.20:5060", "udp", time.Hour)
	if _, ok := svc.IsPeerResponseRouteReady("34020000001320000001", "resource.map-1", time.Now().UTC()); ok {
		t.Fatal("expected readiness to stay false before catalog publication")
	}
	svc.UpsertRemoteCatalogResource("34020000001320000001", gb28181profile.CatalogDevice{DeviceID: "resource.map-1", Name: "camera-1"})
	if _, ok := svc.IsPeerResponseRouteReady("34020000001320000001", "resource.map-1", time.Now().UTC()); !ok {
		t.Fatal("expected readiness after catalog publication")
	}
}
