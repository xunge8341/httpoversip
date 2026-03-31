package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestServiceExecuteLargeObjectRangeStreamHundredConcurrentStrictBoundary(t *testing.T) {
	t.Parallel()
	payload := []byte(strings.Repeat("frame-0123456789", 9000))
	options := DefaultOptions()
	options.StrictBoundaryMode = true
	options.RangeFetchChunkBytes = 64 * 1024
	options.DefaultRequestTimeout = 5 * time.Second
	options.DefaultResponseHeaderWait = 500 * time.Millisecond
	relay := passthroughRelay{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferLifecycleExecutor{payload: payload}, relay, options, nil)
	svc := NewService(options, relay, nil, nil)
	svc.tunnelExecutor = handlerTunnelExecutor{handler: handler}
	const total = 100
	errCh := make(chan error, total)
	for i := 0; i < total; i++ {
		i := i
		go func() {
			prepared := &PreparedRequest{RequestID: fmt.Sprintf("strict-%03d", i), TraceID: fmt.Sprintf("trace-%03d", i), MappingID: "map-1", Mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base", ResponseMode: "auto"}, Method: http.MethodGet, Headers: http.Header{}, CompactedHeaders: http.Header{}, MaxResponseBodyBytes: int64(len(payload)) + 1024, RequestTimeout: 5 * time.Second, ResponseHeaderTimeout: 500 * time.Millisecond}
			prepared.TargetURL = mustTargetURL(t, fmt.Sprintf("http://gateway/video/demo-%03d.mp4", i))
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			resp, err := svc.executeLargeObjectRangeStream(ctx, prepared)
			if err != nil {
				errCh <- fmt.Errorf("request %s unexpected error: %w", prepared.RequestID, err)
				return
			}
			defer resp.Body.Close()
			body, readErr := io.ReadAll(resp.Body)
			if readErr != nil {
				errCh <- fmt.Errorf("request %s read body: %w", prepared.RequestID, readErr)
				return
			}
			if len(body) != len(payload) {
				errCh <- fmt.Errorf("request %s body length=%d want=%d", prepared.RequestID, len(body), len(payload))
				return
			}
			errCh <- nil
		}()
	}
	for i := 0; i < total; i++ {
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
	}
}
