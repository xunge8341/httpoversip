package proxy

import (
	"context"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	"net/http"
	"testing"
)

func TestInboundTunnelRequestHandlerStrictBoundaryTransferOpenResponseHasNoBody(t *testing.T) {
	relay := passthroughRelay{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferLifecycleExecutor{payload: []byte("abcdefghijklmnopqrstuvwxyz")}, relay, DefaultOptions(), nil)
	handler.strictBoundaryMode = true
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-open-compact", RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: tunnelStageRequestTransferOpen, RequestPath: "/video/demo.mp4", ResponseMode: proxyResponseModeFragmented, RequestMetadata: rtpRequestMetadata()})
	if err != nil {
		t.Fatalf("HandleTunnelRequest() error = %v", err)
	}
	if len(controls) != 1 {
		t.Fatalf("expected single inline control, got %d controls", len(controls))
	}
	if controls[0].BodyBase64 != "" || controls[0].ContentLength != 0 || controls[0].BodyLength != 0 {
		t.Fatalf("expected compact transfer response without body, got %+v", controls[0])
	}
}
