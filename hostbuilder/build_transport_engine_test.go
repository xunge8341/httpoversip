package hostbuilder

import (
	"log/slog"
	"testing"
)

func TestBuildTransportEngine_InstallsAuthFilterWhenConfigured(t *testing.T) {
	engine := buildTransportEngine(Options{TransportAuthToken: "field-boundary-token", TransportMaxPacketBytes: 1024, Proxy: ProxyOptions{StrictBoundaryMode: true}}, slog.Default(), nil)
	var found bool
	for _, f := range engine.Filters() {
		if f != nil && f.Name() == "auth_filter" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("buildTransportEngine() did not install auth_filter when strict boundary auth is configured")
	}
}

func TestBuildTransportEngine_DoesNotInstallAuthFilterWhenDisabled(t *testing.T) {
	engine := buildTransportEngine(Options{TransportMaxPacketBytes: 1024}, slog.Default(), nil)
	for _, f := range engine.Filters() {
		if f != nil && f.Name() == "auth_filter" {
			t.Fatalf("buildTransportEngine() unexpectedly installed auth_filter")
		}
	}
}
