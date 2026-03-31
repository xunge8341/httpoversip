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

type largeUploadCloseExecutor struct{ body []byte }

func (e *largeUploadCloseExecutor) Execute(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	_ = ctx
	body, err := prepared.ReadBody()
	if err != nil {
		return nil, err
	}
	e.body = body
	payload := strings.Repeat("upload-close-response-", 512)
	return &http.Response{StatusCode: http.StatusCreated, Status: "201 Created", Header: http.Header{"Content-Type": {"text/plain; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(payload)), ContentLength: int64(len(payload))}, nil
}

func TestUploadTransferCloseKeepsFinalOriginResponseOnNormalPlannerPath(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	exec := &largeUploadCloseExecutor{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, exec, relay, DefaultOptions(), nil)
	openControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-open", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferOpen, RequestPath: "/videos/ingest", BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferTotalLengthHeader, Value: "11"}}})
	if err != nil {
		t.Fatalf("upload open: %v", err)
	}
	sessionID := findControlHeader(openControls[len(openControls)-1], transferSessionIDHeader)
	_, err = handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-chunk-1", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferChunk, BodyBase64: base64.StdEncoding.EncodeToString([]byte("hello world")), BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "0"}, {Key: transferLengthHeader, Value: "11"}}})
	if err != nil {
		t.Fatalf("upload chunk: %v", err)
	}
	closeControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-close", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferClose, RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}}})
	if err != nil {
		t.Fatalf("upload close: %v", err)
	}
	if exec.body == nil || string(exec.body) != "hello world" {
		t.Fatalf("unexpected executor body %q", string(exec.body))
	}
	if len(closeControls) <= 1 {
		t.Fatalf("expected upload-close success to stay on normal planner path, got %d controls", len(closeControls))
	}
	if closeControls[0].TunnelStage != gb28181service.TunnelStageResponseStart {
		t.Fatalf("expected ResponseStart, got %s", closeControls[0].TunnelStage)
	}
	if closeControls[len(closeControls)-1].TunnelStage != gb28181service.TunnelStageResponseEnd {
		t.Fatalf("expected ResponseEnd, got %s", closeControls[len(closeControls)-1].TunnelStage)
	}
}

func TestUploadTransferChunkStillReturnsCompactManagementAck(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	exec := &captureUploadExecutor{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, exec, relay, DefaultOptions(), nil)
	openControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-open", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferOpen, RequestPath: "/videos/ingest", BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferTotalLengthHeader, Value: "6"}}})
	if err != nil {
		t.Fatalf("upload open: %v", err)
	}
	if len(openControls) != 1 || openControls[0].BodyBase64 != "" {
		t.Fatalf("expected compact upload-open ack, got %+v", openControls)
	}
	sessionID := findControlHeader(openControls[len(openControls)-1], transferSessionIDHeader)
	chunkControls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "upload-chunk-1", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferChunk, BodyBase64: base64.StdEncoding.EncodeToString([]byte("hello!")), BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sessionID}, {Key: transferOffsetHeader, Value: "0"}, {Key: transferLengthHeader, Value: "6"}}})
	if err != nil {
		t.Fatalf("upload chunk: %v", err)
	}
	if len(chunkControls) != 1 {
		t.Fatalf("expected single compact upload-chunk ack, got %d", len(chunkControls))
	}
	if chunkControls[0].BodyBase64 != "" || chunkControls[0].ContentLength != 0 || chunkControls[0].BodyLength != 0 {
		t.Fatalf("expected header-only upload-chunk ack, got %+v", chunkControls[0])
	}
	if findControlHeader(chunkControls[0], transferAckOffsetHeader) != "6" {
		t.Fatalf("expected ack offset 6")
	}
}
