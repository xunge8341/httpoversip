package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	gb28181service "httpoversip/transport/gb28181"
)

func TestBuildProxyPlanBuildsTunnelControl(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	svc := NewService(Options{CompactUDPHeaders: true}, relay, nil, nil)

	req := httptest.NewRequest(
		http.MethodPost,
		"http://example.com/files/demo.bin?download=1",
		http.NoBody,
	)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set(DownloadTransferIDHeader, "transfer-1")

	mapping := Mapping{
		MappingID:      "map-1",
		DeviceID:       "34020000001320000001",
		Enabled:        true,
		TargetBaseURL:  "http://upstream.local/base",
		AllowedMethods: []string{"POST"},
	}

	plan, err := svc.BuildProxyPlan(mapping, req)
	if err != nil {
		t.Fatalf("build proxy plan: %v", err)
	}
	if plan.Prepared.TunnelControl.Method != http.MethodPost {
		t.Fatalf("unexpected tunnel method %s", plan.Prepared.TunnelControl.Method)
	}
	if plan.Prepared.TunnelControl.RequestPath != "/base/files/demo.bin" {
		t.Fatalf("unexpected tunnel path %s", plan.Prepared.TunnelControl.RequestPath)
	}
	if plan.Prepared.CompactedHeaders.Get(DownloadTransferIDHeader) == "" {
		t.Fatalf("expected compacted headers to keep transfer id")
	}
}

func TestForwardExecutesUpstreamRequest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/base/echo" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("X-SIPTunnel-Mapping-ID") != "map-1" {
			t.Fatalf("missing mapping header")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	svc := NewService(DefaultOptions(), relay, NewHTTPExecutor(DefaultOptions(), nil), nil)

	req := httptest.NewRequest(http.MethodGet, "http://proxy.local/echo", http.NoBody)
	mapping := Mapping{
		MappingID:     "map-1",
		DeviceID:      "34020000001320000001",
		Enabled:       true,
		TargetBaseURL: upstream.URL + "/base",
	}

	result, err := svc.Forward(context.Background(), mapping, req)
	if err != nil {
		t.Fatalf("forward: %v", err)
	}
	defer result.Response.Body.Close()

	body, err := io.ReadAll(result.Response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "ok" {
		t.Fatalf("unexpected body %q", string(body))
	}
}
