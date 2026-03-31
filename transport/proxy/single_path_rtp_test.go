package proxy

import (
	"context"
	"net/http"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestNormalizeOptionsForcesSinglePathRTP(t *testing.T) {
	opts := DefaultOptions()
	if opts.TunnelDeliveryMode != "rtp" {
		t.Fatalf("default tunnel delivery mode = %q, want rtp", opts.TunnelDeliveryMode)
	}
	if opts.AllowMessageChunkFallback {
		t.Fatal("default allow_message_chunk_fallback should be false")
	}
	normalized := NormalizeOptions(Options{TunnelDeliveryMode: "legacy", AllowMessageChunkFallback: true})
	if normalized.TunnelDeliveryMode != "rtp" {
		t.Fatalf("normalized tunnel delivery mode = %q, want rtp", normalized.TunnelDeliveryMode)
	}
	if normalized.AllowMessageChunkFallback {
		t.Fatal("normalized allow_message_chunk_fallback should remain false")
	}
}

func TestHandleTransferOpenRequiresRTPAdvert(t *testing.T) {
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferOpenProbeExecutor{}, passthroughRelay{}, DefaultOptions(), nil)
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-open-no-rtp", RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: tunnelStageRequestTransferOpen, RequestPath: "/video/demo.mp4"})
	if err != nil {
		t.Fatalf("HandleTunnelRequest(open) error = %v", err)
	}
	if len(controls) == 0 {
		t.Fatal("expected response controls")
	}
	if controls[len(controls)-1].StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", controls[len(controls)-1].StatusCode, http.StatusBadRequest)
	}
}

func TestServiceUsesRTPSinglePathForDownload(t *testing.T) {
	svc := NewService(DefaultOptions(), passthroughRelay{}, nil, nil)
	prepared := &PreparedRequest{Method: http.MethodGet, Headers: http.Header{}, CompactedHeaders: http.Header{}}
	if !svc.shouldUseRTPDataPlane(prepared) {
		t.Fatal("expected GET download to force RTP single path")
	}
}
