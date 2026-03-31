package proxy

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type passthroughRelay struct{}

func (passthroughRelay) PlanRequest(control gb28181profile.DeviceControl) (*gb28181service.FragmentPlan, error) {
	return &gb28181service.FragmentPlan{Mode: "inline", Control: control}, nil
}
func (passthroughRelay) PlanResponse(control gb28181profile.DeviceControl) (*gb28181service.FragmentPlan, error) {
	return &gb28181service.FragmentPlan{Mode: "inline", Control: control}, nil
}

type handlerTunnelExecutor struct{ handler *InboundTunnelRequestHandler }

func (e handlerTunnelExecutor) ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected ExecuteIntent call")
}

func (e handlerTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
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
	for _, key := range []string{transferSessionIDHeader, transferAckOffsetHeader, transferResumeOffsetHeader, transferWindowBytesHeader, transferTotalLengthHeader, transferDirectionHeader, transferDeliveryFamilyHeader, transferRTPListenIPHeader, transferRTPListenPortHeader, transferRTPTransferIDHeader, transferRTPPayloadBytesHeader, transferRTPProfileHeader} {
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
	if headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", firstString(last.BodyContentType, "application/json"))
	}
	return &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)), Header: headers, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
}

func TestServiceExecuteUploadObjectTransfer(t *testing.T) {
	relay := passthroughRelay{}
	capture := &captureUploadExecutor{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, capture, relay, DefaultOptions(), nil)
	svc := NewService(DefaultOptions(), relay, nil, nil)
	svc.tunnelExecutor = handlerTunnelExecutor{handler: handler}

	bodyPath := t.TempDir() + "/body.bin"
	if err := os.WriteFile(bodyPath, []byte("upload-body-via-service"), 0o600); err != nil {
		t.Fatalf("write body: %v", err)
	}
	prepared := &PreparedRequest{RequestID: "req-upload", TraceID: "trace-upload", MappingID: "map-up", Mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload", ResponseMode: "auto"}, Method: http.MethodPost, Headers: http.Header{"Content-Type": {"application/octet-stream"}}, CompactedHeaders: http.Header{"Content-Type": {"application/octet-stream"}}, BodyTempFile: bodyPath, BodyContentLength: int64(len("upload-body-via-service"))}
	resp, err := svc.executeUploadObjectTransfer(context.Background(), prepared)
	if err != nil {
		t.Fatalf("executeUploadObjectTransfer: %v", err)
	}
	defer resp.Body.Close()
	if capture.body == nil || string(capture.body) != "upload-body-via-service" {
		t.Fatalf("captured upload body = %q", string(capture.body))
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 created, got %d", resp.StatusCode)
	}
}
