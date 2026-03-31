package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	gb28181service "httpoversip/transport/gb28181"
)

func TestHandleReverseOperationByID(t *testing.T) {
	svc := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	svc.UpsertReverseProxyIntent(gb28181service.ReverseProxyIntent{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", State: "request_cached"})
	h := &handler{deps: Dependencies{GB28181Service: svc}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reverse/operations/req-1", nil)
	rec := httptest.NewRecorder()
	h.handleReverseOperationByID(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusAccepted)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload["request_id"] != "req-1" {
		t.Fatalf("unexpected payload: %s", rec.Body.String())
	}
}
