package proxy

import (
	"net/http"
	"testing"
)

func TestParseTransferSessionResponseRequiresPositiveTotalLength(t *testing.T) {
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{transferSessionIDHeader: {"sess-1"}, transferDirectionHeader: {transferDirectionDownload}}}
	if _, err := parseTransferSessionResponse(resp); err == nil {
		t.Fatal("expected missing total length error")
	}
}
