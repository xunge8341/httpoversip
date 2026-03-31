package proxy

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type captureUploadExecutor struct {
	body []byte
}

func (e *captureUploadExecutor) Execute(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	_ = ctx
	body, err := prepared.ReadBody()
	if err != nil {
		return nil, err
	}
	e.body = body
	return &http.Response{StatusCode: http.StatusCreated, Status: "201 Created", Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"uploaded":true}`))}, nil
}

func decodeFinalBody(t *testing.T, controls []gb28181profile.DeviceControl) string {
	t.Helper()
	body, err := base64.StdEncoding.DecodeString(strings.TrimSpace(controls[len(controls)-1].BodyBase64))
	if err != nil {
		t.Fatalf("decode final body: %v", err)
	}
	return string(body)
}

func TestInboundTunnelRequestHandlerUploadTransferLifecycle(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	exec := &captureUploadExecutor{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, exec, relay, DefaultOptions(), nil)

	openControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-open", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferOpen, RequestPath: "/videos/ingest", BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferTotalLengthHeader, Value: "11"}}})
	if err != nil {
		t.Fatalf("upload open: %v", err)
	}
	sessionID := findControlHeader(openControls[len(openControls)-1], transferSessionIDHeader)
	if sessionID == "" {
		t.Fatalf("expected upload transfer session id")
	}

	chunk1, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-chunk-1", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferChunk, BodyBase64: base64.StdEncoding.EncodeToString([]byte("hello ")), BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "0"}, {Key: transferLengthHeader, Value: "6"}}})
	if err != nil {
		t.Fatalf("upload chunk1: %v", err)
	}
	if findControlHeader(chunk1[len(chunk1)-1], transferAckOffsetHeader) != "6" {
		t.Fatalf("expected ack offset 6")
	}

	conflict, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-conflict", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferChunk, BodyBase64: base64.StdEncoding.EncodeToString([]byte("bad")), BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "0"}, {Key: transferLengthHeader, Value: "3"}}})
	if err != nil {
		t.Fatalf("upload conflict chunk: %v", err)
	}
	if conflict[len(conflict)-1].StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d", conflict[len(conflict)-1].StatusCode)
	}
	if findControlHeader(conflict[len(conflict)-1], transferResumeOffsetHeader) != "6" {
		t.Fatalf("expected resume offset 6")
	}

	chunk2, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-chunk-2", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferChunk, BodyBase64: base64.StdEncoding.EncodeToString([]byte("world")), BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "6"}, {Key: transferLengthHeader, Value: "5"}}})
	if err != nil {
		t.Fatalf("upload chunk2: %v", err)
	}
	if findControlHeader(chunk2[len(chunk2)-1], transferAckOffsetHeader) != "11" {
		t.Fatalf("expected ack offset 11")
	}

	closeControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-close", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferClose, RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}}})
	if err != nil {
		t.Fatalf("upload close: %v", err)
	}
	if exec.body == nil || string(exec.body) != "hello world" {
		t.Fatalf("expected executor body 'hello world', got %q", string(exec.body))
	}
	if closeControls[len(closeControls)-1].StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 close response, got %d", closeControls[len(closeControls)-1].StatusCode)
	}
	if !strings.Contains(decodeFinalBody(t, closeControls), "uploaded") {
		t.Fatalf("expected uploaded response body")
	}
}

func TestInboundTunnelRequestHandlerUploadTransferCloseRequiresFullBody(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	exec := &captureUploadExecutor{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, exec, relay, DefaultOptions(), nil)

	openControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-open", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferOpen, RequestPath: "/videos/ingest", BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferTotalLengthHeader, Value: "10"}}})
	if err != nil {
		t.Fatalf("upload open: %v", err)
	}
	sessionID := findControlHeader(openControls[len(openControls)-1], transferSessionIDHeader)
	_, err = handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-chunk-1", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferChunk, BodyBase64: base64.StdEncoding.EncodeToString([]byte("abc")), BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "0"}, {Key: transferLengthHeader, Value: "3"}}})
	if err != nil {
		t.Fatalf("upload chunk: %v", err)
	}
	closeControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-close", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferClose, RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}}})
	if err != nil {
		t.Fatalf("upload close: %v", err)
	}
	if closeControls[len(closeControls)-1].StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 incomplete upload, got %d", closeControls[len(closeControls)-1].StatusCode)
	}
	if exec.body != nil {
		t.Fatalf("executor should not run for incomplete upload")
	}
}
