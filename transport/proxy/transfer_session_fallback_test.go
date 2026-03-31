package proxy

import (
	"net/http"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestFallbackTransferSessionIDMatchesOriginTransferRuntimeSeed(t *testing.T) {
	reqID := "exp-lan-secure-http-16888-get-1774783818764653700-1-xfer-open"
	total := int64(123456)
	resp := &http.Response{Header: http.Header{transferTotalLengthHeader: {"123456"}}}
	control := gb28181profile.DeviceControl{TunnelStage: tunnelStageRequestTransferOpen, RequestID: reqID}

	got := fallbackTransferSessionID(control, resp)
	want := compactTransferSessionID(fallbackTransferSessionSeed(reqID, total))
	if got != want {
		t.Fatalf("fallbackTransferSessionID() = %q, want %q", got, want)
	}
	originWant := fallbackOriginTransferSessionID(&originTransferSession{Prepared: &PreparedRequest{RequestID: reqID}, TotalLength: total})
	if got != originWant {
		t.Fatalf("upstream/downstream fallback ids differ: upstream=%q downstream=%q", got, originWant)
	}
}

func TestBuildOriginTransferOpenResponseCarriesRequiredMetadata(t *testing.T) {
	resp := buildOriginTransferOpenResponse("req-1", "map-1", "ts-abc", &originTransferSession{TotalLength: 42, ContentType: "video/mp4", ETag: "\"etag-1\"", LastModified: "Mon, 01 Jan 2026 00:00:00 GMT", AcceptRanges: true})
	if got := resp.Header.Get(transferSessionIDHeader); got != "ts-abc" {
		t.Fatalf("session id = %q", got)
	}
	if got := resp.Header.Get(transferTotalLengthHeader); got != "42" {
		t.Fatalf("total length = %q", got)
	}
	if got := resp.Header.Get(transferDirectionHeader); got != transferDirectionDownload {
		t.Fatalf("direction = %q", got)
	}
	if got := resp.Header.Get("Accept-Ranges"); got != "bytes" {
		t.Fatalf("accept-ranges = %q", got)
	}
}
