package proxy

import (
	"net/http"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestSessionOpenDedupStoreAndFind(t *testing.T) {
	rt := newSessionOpenDedupRuntime()
	key := buildSessionOpenDedupKey(gb28181profile.DeviceControl{
		RequestID: "req-1",
		Method: http.MethodGet,
		RequestPath: "/a",
		RawQuery: "bytes=8",
	}, "sess-1")
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{transferSessionIDHeader: {"sess-1"}}}
	rt.Store(key, resp)
	entry, ok := rt.Find(key)
	if !ok {
		t.Fatal("expected dedup hit")
	}
	if got := entry.Headers.Get(transferSessionIDHeader); got != "sess-1" {
		t.Fatalf("session id=%q", got)
	}
}
