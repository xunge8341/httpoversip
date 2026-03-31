package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	transportproxy "httpoversip/transport/proxy"
)

func TestExposureEndpointsAreGone(t *testing.T) {
	srv := NewServer(":0", Dependencies{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/exposures", nil)
	rr := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone, got %d", rr.Code)
	}
}

type testProxyMappingRepository struct{ mapping transportproxy.Mapping }

func (r testProxyMappingRepository) ListMappings(context.Context) ([]transportproxy.Mapping, error) {
	return []transportproxy.Mapping{r.mapping}, nil
}
func (r testProxyMappingRepository) GetMapping(_ context.Context, mappingID string) (transportproxy.Mapping, bool, error) {
	if mappingID != r.mapping.MappingID {
		return transportproxy.Mapping{}, false, nil
	}
	return r.mapping, true, nil
}

func TestMappingIngressServerPreservesOriginalPath(t *testing.T) {
	var gotPath, gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()
	options := transportproxy.DefaultOptions()
	proxyService := transportproxy.NewService(options, nil, transportproxy.NewHTTPExecutor(options, nil), nil)
	srv := NewMappingIngressServer(":0", "map-port-001", Dependencies{
		ProxyMappingRepository: testProxyMappingRepository{mapping: transportproxy.Mapping{MappingID: "map-port-001", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: upstream.URL}},
		ProxyService:           proxyService,
	})
	req := httptest.NewRequest(http.MethodGet, "http://proxy.local/download/random?bytes=1024&rate_bps=2048", nil)
	rr := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if gotPath != "/download/random" {
		t.Fatalf("forward path = %s, want /download/random", gotPath)
	}
	if gotQuery != "bytes=1024&rate_bps=2048" {
		t.Fatalf("forward query = %s", gotQuery)
	}
}
