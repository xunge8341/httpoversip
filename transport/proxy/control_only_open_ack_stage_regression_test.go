package proxy

import (
	"context"
	"net/http"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func TestHandleTransferOpenCompactAckUsesResponseEnd(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	handler := NewInboundTunnelRequestHandler(
		fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}},
		transferOpenProbeExecutor{},
		relay,
		DefaultOptions(),
		nil,
	)
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{
		RequestID:       "req-open-response-end",
		RelatedCode:     "map-1",
		Method:          http.MethodGet,
		TunnelStage:     tunnelStageRequestTransferOpen,
		RequestPath:     "/video/demo.mp4",
		ResponseMode:    proxyResponseModeFragmented,
		RequestMetadata: rtpRequestMetadata(),
	})
	if err != nil {
		t.Fatalf("HandleTunnelRequest(open) error = %v", err)
	}
	if len(controls) != 1 {
		t.Fatalf("expected single compact control, got %d", len(controls))
	}
	if got := controls[0].TunnelStage; got != gb28181service.TunnelStageResponseEnd {
		t.Fatalf("compact transfer-open ack stage = %q, want %q", got, gb28181service.TunnelStageResponseEnd)
	}
	if got := findControlHeader(controls[0], transferTotalLengthHeader); got != "26" {
		t.Fatalf("transfer total length = %q, want %q", got, "26")
	}
}
