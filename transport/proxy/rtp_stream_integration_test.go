package proxy

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type recordingTunnelExecutor struct {
	handler *InboundTunnelRequestHandler
}

func (e *recordingTunnelExecutor) ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected ExecuteIntent call")
}

func (e *recordingTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	controls, err := e.handler.HandleTunnelRequest(ctx, plan.Prepared.TunnelControl)
	if err != nil {
		return nil, err
	}
	last := controls[len(controls)-1]
	headers := make(http.Header)
	for _, item := range last.Headers {
		if strings.TrimSpace(item.Key) != "" {
			headers.Add(item.Key, item.Value)
		}
	}
	for _, key := range []string{transferSessionIDHeader, transferAckOffsetHeader, transferResumeOffsetHeader, transferWindowBytesHeader, transferTotalLengthHeader, transferDirectionHeader, transferDeliveryFamilyHeader, transferRTPTransferIDHeader, transferRTPPayloadBytesHeader, transferRTPProfileHeader} {
		if value := findControlHeader(last, key); value != "" {
			headers.Set(key, value)
		}
	}
	body := ""
	if strings.TrimSpace(last.BodyBase64) != "" {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(last.BodyBase64))
		if err != nil {
			return nil, err
		}
		body = string(decoded)
	}
	statusCode := last.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	return &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)), Header: headers, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
}

type rtpOriginExecutor struct{ payload []byte }

func (e rtpOriginExecutor) Execute(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	_ = ctx
	if strings.EqualFold(prepared.Method, http.MethodHead) {
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Content-Length": {fmt.Sprintf("%d", len(e.payload))}, "Accept-Ranges": {"bytes"}, "Content-Type": {"application/octet-stream"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Content-Type": {"application/octet-stream"}, "Content-Length": {fmt.Sprintf("%d", len(e.payload))}}, Body: io.NopCloser(bytes.NewReader(e.payload)), ContentLength: int64(len(e.payload))}, nil
}

func TestExecuteLargeObjectRTPStream(t *testing.T) {
	payload := []byte(strings.Repeat("rtp-main-path-", 4096))
	opts := DefaultOptions()
	opts.TunnelDeliveryMode = "rtp"
	opts.AllowMessageChunkFallback = false
	opts.LocalMediaIP = "127.0.0.1"
	opts.LocalMediaPortStart = 32100
	opts.LocalMediaPortEnd = 32120
	opts.RTPPayloadBytes = 1200
	opts.RTPFirstDataTimeout = 5 * time.Second
	opts.RTPIdleTimeout = 5 * time.Second

	mapping := Mapping{MappingID: "map-rtp", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/download", ResponseMode: "auto", MaxInlineResponseBody: 1024}
	originExec := rtpOriginExecutor{payload: payload}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: mapping}, originExec, passthroughRelay{}, opts, nil)
	rec := &recordingTunnelExecutor{handler: handler}

	svc := NewService(opts, passthroughRelay{}, nil, nil)
	svc.tunnelExecutor = rec

	prepared := &PreparedRequest{RequestID: "req-rtp-1", TraceID: "trace-rtp-1", MappingID: mapping.MappingID, Mapping: mapping, Method: http.MethodGet, Headers: http.Header{}, CompactedHeaders: http.Header{}, MaxResponseBodyBytes: int64(len(payload)), RequestTimeout: 20 * time.Second}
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
		t.Fatalf("response payload mismatch: got=%d want=%d", len(got), len(payload))
	}
}
