package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWrapBearerAuthRejectsMissingToken(t *testing.T) {
	h := WrapBearerAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), AuthPolicy{BearerToken: "secret"})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runtime", nil)
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("unexpected status %d", resp.Code)
	}
}

func TestWrapBearerAuthAllowsExemptPath(t *testing.T) {
	h := WrapBearerAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), AuthPolicy{BearerToken: "secret", ExemptPaths: map[string]struct{}{"/healthz": {}}})
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("unexpected status %d", resp.Code)
	}
}
