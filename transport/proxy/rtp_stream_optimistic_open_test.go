package proxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type delayedRTPAckExecutor struct{ handler *InboundTunnelRequestHandler }

func (e *delayedRTPAckExecutor) ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected ExecuteIntent call")
}

func (e *delayedRTPAckExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	controls, err := e.handler.HandleTunnelRequest(ctx, plan.Prepared.TunnelControl)
	if err != nil {
		return nil, err
	}
	time.Sleep(2 * time.Second)
	last := controls[len(controls)-1]
	headers := make(http.Header)
	for _, item := range last.Headers {
		if strings.TrimSpace(item.Key) != "" {
			headers.Add(item.Key, item.Value)
		}
	}
	statusCode := last.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	return &http.Response{
		StatusCode: statusCode,
		Status:     fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)),
		Header:     headers,
		Body:       io.NopCloser(strings.NewReader("")),
	}, nil
}

func TestExecuteLargeObjectRTPStreamDoesNotBlockOnDelayedOpenAck(t *testing.T) {
	payload := []byte(strings.Repeat("rtp-fast-", 2048))
	opts := DefaultOptions()
	opts.TunnelDeliveryMode = "rtp"
	opts.AllowMessageChunkFallback = false
	opts.LocalMediaIP = "127.0.0.1"
	opts.LocalMediaPortStart = 32200
	opts.LocalMediaPortEnd = 32220
	opts.RTPPayloadBytes = 1200
	opts.RTPOpenTimeout = 500 * time.Millisecond
	opts.RTPFirstDataTimeout = 4 * time.Second
	opts.RTPIdleTimeout = 4 * time.Second

	mapping := Mapping{
		MappingID:             "map-rtp",
		DeviceID:              "34020000001320000001",
		Enabled:               true,
		TargetBaseURL:         "http://local.service/download",
		ResponseMode:          "auto",
		MaxInlineResponseBody: 1024,
	}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: mapping}, rtpOriginExecutor{payload: payload}, passthroughRelay{}, opts, nil)
	svc := NewService(opts, passthroughRelay{}, nil, nil)
	svc.tunnelExecutor = &delayedRTPAckExecutor{handler: handler}

	prepared := &PreparedRequest{
		RequestID:            "req-rtp-optimistic",
		TraceID:              "trace-rtp-optimistic",
		MappingID:            mapping.MappingID,
		Mapping:              mapping,
		Method:               http.MethodGet,
		Headers:              http.Header{},
		CompactedHeaders:     http.Header{},
		MaxResponseBodyBytes: int64(len(payload)),
		RequestTimeout:       8 * time.Second,
	}
	resp, err := svc.executeLargeObjectRTPStream(context.Background(), prepared)
	if err != nil {
		t.Fatalf("executeLargeObjectRTPStream: %v", err)
	}
	defer resp.Body.Close()

	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch got=%d want=%d", len(got), len(payload))
	}
}
