package proxy

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func TestParseRequestedRangeScenarios(t *testing.T) {
	tests := []struct {
		name      string
		header    string
		total     int64
		want      byteRange
		partial   bool
		wantError bool
	}{
		{name: "empty", header: "", total: 100, want: byteRange{}, partial: false},
		{name: "full tail", header: "bytes=10-", total: 100, want: byteRange{start: 10, end: 99}, partial: true},
		{name: "explicit", header: "bytes=5-9", total: 100, want: byteRange{start: 5, end: 9}, partial: true},
		{name: "suffix", header: "bytes=-10", total: 100, want: byteRange{start: 90, end: 99}, partial: true},
		{name: "clamp", header: "bytes=95-999", total: 100, want: byteRange{start: 95, end: 99}, partial: true},
		{name: "multi-range rejected", header: "bytes=0-1,2-3", total: 100, wantError: true},
		{name: "invalid start", header: "bytes=100-101", total: 100, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, partial, err := parseRequestedRange(tt.header, tt.total)
			if (err != nil) != tt.wantError {
				t.Fatalf("parseRequestedRange() error = %v, wantError %v", err, tt.wantError)
			}
			if tt.wantError {
				return
			}
			if got != tt.want || partial != tt.partial {
				t.Fatalf("parseRequestedRange() = %+v partial=%v, want %+v partial=%v", got, partial, tt.want, tt.partial)
			}
		})
	}
}

func TestShouldHonorIfRange(t *testing.T) {
	headers := http.Header{"ETag": {"\"v1\""}, "Last-Modified": {"Sat, 28 Mar 2026 10:00:00 GMT"}}
	if !shouldHonorIfRange("\"v1\"", headers) {
		t.Fatalf("expected matching etag to honor If-Range")
	}
	if shouldHonorIfRange("\"v2\"", headers) {
		t.Fatalf("expected mismatched etag to reject If-Range")
	}
	headers.Del("ETag")
	if !shouldHonorIfRange("Sat, 28 Mar 2026 10:00:00 GMT", headers) {
		t.Fatalf("expected matching last-modified to honor If-Range")
	}
}

func TestEnsureTunnelControlBuildsUploadTransferOpen(t *testing.T) {
	svc := NewService(DefaultOptions(), nil, nil, nil)
	prepared := &PreparedRequest{
		Method:            http.MethodPost,
		MappingID:         "map-1",
		Mapping:           Mapping{MappingID: "map-1", ResponseMode: "auto"},
		Headers:           http.Header{"Content-Type": {"application/octet-stream"}},
		CompactedHeaders:  http.Header{},
		BodyTempFile:      "/tmp/fake-body",
		BodyContentLength: 8,
	}
	if err := svc.ensureTunnelControl(prepared); err != nil {
		t.Fatalf("ensureTunnelControl() error = %v", err)
	}
	if prepared.TunnelControl.TunnelStage != tunnelStageRequestUploadTransferOpen {
		t.Fatalf("expected upload transfer open stage, got %s", prepared.TunnelControl.TunnelStage)
	}
}

type transferLifecycleExecutor struct{ payload []byte }

func (e transferLifecycleExecutor) Execute(_ context.Context, prepared *PreparedRequest) (*http.Response, error) {
	if strings.EqualFold(prepared.Method, http.MethodHead) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header: http.Header{
				"Content-Length": {strconv.Itoa(len(e.payload))},
				"Accept-Ranges":  {"bytes"},
				"Content-Type":   {"video/mp4"},
				"ETag":           {"\"etag-1\""},
			},
			Body: io.NopCloser(strings.NewReader("")),
		}, nil
	}
	start, end := int64(0), int64(len(e.payload)-1)
	if rng := strings.TrimSpace(prepared.Headers.Get("Range")); rng != "" {
		parsed, partial, err := parseRequestedRange(rng, int64(len(e.payload)))
		if err != nil {
			return &http.Response{StatusCode: http.StatusRequestedRangeNotSatisfiable, Status: "416 Requested Range Not Satisfiable", Header: http.Header{"Content-Range": {fmt.Sprintf("bytes */%d", len(e.payload))}}, Body: io.NopCloser(strings.NewReader("bad range"))}, nil
		}
		if partial {
			start, end = parsed.start, parsed.end
		}
	}
	body := e.payload[start : end+1]
	headers := http.Header{"Content-Type": {"video/mp4"}, "Content-Length": {strconv.Itoa(len(body))}, "Accept-Ranges": {"bytes"}, "ETag": {"\"etag-1\""}, transferTotalLengthHeader: {strconv.Itoa(len(e.payload))}}
	status := http.StatusOK
	if prepared.Headers.Get("Range") != "" {
		status = http.StatusPartialContent
		headers.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(e.payload)))
	}
	return &http.Response{StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), Header: headers, Body: io.NopCloser(strings.NewReader(string(body))), ContentLength: int64(len(body))}, nil
}

func decodeControlBody(t *testing.T, controls []gb28181profile.DeviceControl) string {
	t.Helper()
	if len(controls) == 0 {
		t.Fatalf("expected controls")
	}
	body, err := base64.StdEncoding.DecodeString(strings.TrimSpace(controls[len(controls)-1].BodyBase64))
	if err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return string(body)
}

func findControlHeader(control gb28181profile.DeviceControl, key string) string {
	for _, item := range control.Headers {
		if strings.EqualFold(strings.TrimSpace(item.Key), strings.TrimSpace(key)) {
			return strings.TrimSpace(item.Value)
		}
	}
	return ""
}

func TestInboundTunnelRequestHandlerTransferSessionLifecycle(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferLifecycleExecutor{payload: []byte("abcdefghijklmnopqrstuvwxyz")}, relay, DefaultOptions(), nil)
	openControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-open", RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: tunnelStageRequestTransferOpen, RequestPath: "/video/demo.mp4", RequestMetadata: rtpRequestMetadata()})
	if err != nil {
		t.Fatalf("transfer open: %v", err)
	}
	if openControls[len(openControls)-1].BodyBase64 != "" {
		t.Fatalf("expected compact transfer open response without body")
	}
	sessionID := findControlHeader(openControls[len(openControls)-1], transferSessionIDHeader)
	if sessionID == "" {
		t.Fatalf("expected transfer session id header")
	}
	chunkControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-chunk", RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: tunnelStageRequestTransferChunk, RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "2"}, {Key: transferLengthHeader, Value: "4"}}})
	if err != nil {
		t.Fatalf("transfer chunk: %v", err)
	}
	if chunkControls[len(chunkControls)-1].StatusCode != http.StatusGone {
		t.Fatalf("expected deprecated chunk path to return 410, got %d", chunkControls[len(chunkControls)-1].StatusCode)
	}
	closeControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-close", RelatedCode: "map-1", Method: http.MethodDelete, TunnelStage: tunnelStageRequestTransferClose, RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}}})
	if err != nil {
		t.Fatalf("transfer close: %v", err)
	}
	if closeControls[len(closeControls)-1].BodyBase64 != "" {
		t.Fatalf("expected compact transfer close response without body")
	}
	afterCloseControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-after-close", RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: tunnelStageRequestTransferChunk, RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "0"}, {Key: transferLengthHeader, Value: "2"}}})
	if err != nil {
		t.Fatalf("transfer after close: %v", err)
	}
	if afterCloseControls[len(afterCloseControls)-1].StatusCode != http.StatusGone {
		t.Fatalf("expected 410 after close, got %d", afterCloseControls[len(afterCloseControls)-1].StatusCode)
	}
}

func TestShouldStreamLargeObjectPrefersPlaybackAndLargeResponse(t *testing.T) {
	svc := NewService(DefaultOptions(), nil, nil, nil)
	prepared := &PreparedRequest{
		Method:               http.MethodGet,
		MappingID:            "map-1",
		Mapping:              Mapping{MappingID: "map-1", ResponseMode: "auto", DeviceID: "d1"},
		Headers:              http.Header{"Range": {"bytes=0-1023"}},
		CompactedHeaders:     http.Header{"Range": {"bytes=0-1023"}},
		MaxResponseBodyBytes: int64(recommendedInlineBudgetBytes(DefaultOptions())) + 1,
	}
	if !svc.shouldStreamLargeObject(prepared) {
		t.Fatalf("expected playback/large object request to prefer transfer-session streaming")
	}
}
