package proxy

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type fakeMappingLookup struct{ mapping Mapping }

func (f fakeMappingLookup) GetMapping(ctx context.Context, mappingID string) (Mapping, bool, error) {
	_ = ctx
	if mappingID != f.mapping.MappingID {
		return Mapping{}, false, nil
	}
	return f.mapping, true, nil
}

type fakeExecutor struct{}

func (f fakeExecutor) Execute(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	_ = ctx
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
}

type transferOpenProbeExecutor struct{}

func rtpRequestMetadata() []gb28181profile.HeaderKV {
	return []gb28181profile.HeaderKV{
		{Key: transferDeliveryFamilyHeader, Value: "rtp"},
		{Key: transferRTPListenIPHeader, Value: "127.0.0.1"},
		{Key: transferRTPListenPortHeader, Value: "32000"},
		{Key: transferRTPTransferIDHeader, Value: "test-rtp-transfer"},
		{Key: transferRTPPayloadBytesHeader, Value: "1200"},
		{Key: transferRTPProfileHeader, Value: "filetransfer-v1"},
	}
}

func (transferOpenProbeExecutor) Execute(_ context.Context, prepared *PreparedRequest) (*http.Response, error) {
	if strings.EqualFold(prepared.Method, http.MethodHead) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header: http.Header{
				"Content-Length": {"26"},
				"Accept-Ranges":  {"bytes"},
				"Content-Type":   {"video/mp4"},
				"ETag":           {"\"etag-1\""},
			},
			Body: io.NopCloser(strings.NewReader("")),
		}, nil
	}
	return &http.Response{
		StatusCode: http.StatusPartialContent,
		Status:     "206 Partial Content",
		Header: http.Header{
			"Content-Range":  {"bytes 0-25/26"},
			"Content-Length": {"26"},
			"Accept-Ranges":  {"bytes"},
			"Content-Type":   {"video/mp4"},
			"ETag":           {"\"etag-1\""},
		},
		Body: io.NopCloser(strings.NewReader("abcdefghijklmnopqrstuvwxyz")),
	}, nil
}

func TestInboundTunnelRequestHandler(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, fakeExecutor{}, relay, DefaultOptions(), nil)
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-1", RelatedCode: "map-1", Method: http.MethodGet, RequestPath: "/stream/live.m3u8", RawQuery: "channel=1"})
	if err != nil {
		t.Fatalf("HandleTunnelRequest() error = %v", err)
	}
	if len(controls) == 0 {
		t.Fatalf("expected response controls")
	}
	if controls[len(controls)-1].RequestID != "req-1" {
		t.Fatalf("unexpected request id %s", controls[len(controls)-1].RequestID)
	}
}

func TestHandleTransferOpenForcesInlineCompactResponse(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	handler := NewInboundTunnelRequestHandler(
		fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}},
		transferOpenProbeExecutor{},
		relay,
		DefaultOptions(),
		nil,
	)
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{
		RequestID:       "req-open-1",
		RelatedCode:     "map-1",
		Method:          http.MethodGet,
		TunnelStage:     tunnelStageRequestTransferOpen,
		RequestPath:     "/video/demo.mp4",
		ResponseMode:    proxyResponseModeFragmented,
		RequestMetadata: rtpRequestMetadata(),
	})
	if err != nil {
		t.Fatalf("HandleTunnelRequest() error = %v", err)
	}
	if len(controls) != 1 {
		t.Fatalf("expected single inline response control, got %d", len(controls))
	}
	if controls[0].TunnelStage != gb28181service.TunnelStageResponseStart {
		t.Fatalf("unexpected tunnel stage %s", controls[0].TunnelStage)
	}
	if controls[0].ResponseMode != proxyResponseModeInline {
		t.Fatalf("unexpected response mode %s", controls[0].ResponseMode)
	}
	if controls[0].BodyBase64 != "" || controls[0].ContentLength != 0 || controls[0].BodyLength != 0 {
		t.Fatalf("expected compact transfer-open response without body, got %+v", controls[0])
	}
}
