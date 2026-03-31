package proxy

import (
	"context"
	"net/http"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func TestResolveForwardExecutionChainPrefersRTPStreamOverInlinePlan(t *testing.T) {
	svc := NewService(DefaultOptions(), passthroughRelay{}, nil, nil)
	svc.tunnelExecutor = handlerTunnelExecutor{}
	plan := &ProxyPlan{
		Prepared: &PreparedRequest{
			RequestID:        "req-chain-1",
			MappingID:        "map-1",
			Mapping:          Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true},
			Method:           http.MethodGet,
			Headers:          http.Header{},
			CompactedHeaders: http.Header{},
		},
		Plan: &gb28181service.FragmentPlan{Mode: "inline"},
	}
	if got := svc.resolveForwardExecutionChain(plan); got != "rtp_stream" {
		t.Fatalf("resolveForwardExecutionChain() = %q, want %q", got, "rtp_stream")
	}
}

func TestHandleTransferOpenCompactAckCarriesPositiveTransferTotalLength(t *testing.T) {
	relay := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	handler := NewInboundTunnelRequestHandler(
		fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}},
		transferOpenProbeExecutor{},
		relay,
		DefaultOptions(),
		nil,
	)
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{
		RequestID:       "req-open-total-length",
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
	control := controls[0]
	if got := findControlHeader(control, transferTotalLengthHeader); got != "26" {
		t.Fatalf("transfer total length = %q, want %q", got, "26")
	}
	if got := findControlHeader(control, transferDeliveryFamilyHeader); got != "rtp" {
		t.Fatalf("delivery family = %q, want %q", got, "rtp")
	}
	if got := findControlHeader(control, transferRTPTransferIDHeader); got != "test-rtp-transfer" {
		t.Fatalf("rtp transfer id = %q, want %q", got, "test-rtp-transfer")
	}
	if got := findControlHeader(control, transferRTPPayloadBytesHeader); got != "1200" {
		t.Fatalf("rtp payload bytes = %q, want %q", got, "1200")
	}
	if got := findControlHeader(control, transferSessionIDHeader); got == "" {
		t.Fatal("expected transfer session id in compact ResponseStart")
	}
}

func TestParseTransferSessionResponseRejectsAckBodyLengthMasqueradingAsTransferLength(t *testing.T) {
	resp := buildOriginTransferOpenResponse("req-1", "map-1", "ts-1", &originTransferSession{TotalLength: 26, ContentType: "video/mp4", AcceptRanges: true})
	resp.Header.Del(transferTotalLengthHeader)
	resp.Header.Set("Content-Length", "79")
	if _, err := parseTransferSessionResponse(resp); err == nil {
		t.Fatal("expected parseTransferSessionResponse to reject response without transfer_total_length header")
	}
}
