package proxy

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func TestCompactTransferManagementResponseFitsSecureBoundaryBudget(t *testing.T) {
	relay := passthroughRelay{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferLifecycleExecutor{payload: []byte("abcdefghijklmnopqrstuvwxyz")}, relay, DefaultOptions(), nil)
	handler.strictBoundaryMode = true
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{
		RequestID:   "exp-lan-secure-http-16888-get-1774743491599213700-8-xfer-open",
		RelatedCode: "map-1",
		Method:      http.MethodGet,
		TunnelStage: tunnelStageRequestTransferOpen,
		RequestPath: "/",
	})
	if err != nil {
		t.Fatalf("HandleTunnelRequest() error = %v", err)
	}
	if len(controls) != 1 {
		t.Fatalf("expected single compact response, got %d", len(controls))
	}
	cfg := gb28181service.DefaultServiceConfig()
	cfg.AuthToken = "lab-sec-boundary-token-192-168-20260328"
	svc := gb28181service.NewService(cfg, nil)
	peer := gb28181service.PeerState{DeviceID: "31010900002000000001", RemoteAddr: "192.168.137.43:5060", CallbackAddr: "192.168.137.43:5060", Transport: "udp"}
	packet, err := svc.BuildTunnelPacket(peer, controls[0])
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	registry := transport.NewDefaultCodecRegistry()
	codec, ok := registry.Lookup(string(packet.Codec))
	if !ok {
		t.Fatalf("codec %s not found", packet.Codec)
	}
	raw, err := codec.Encode(transport.NewPacketEnvelopeMapper().ToEnvelope(packet))
	if err != nil {
		t.Fatalf("codec.Encode() error = %v", err)
	}
	budget := 1500 - 28 - 256
	if got := len(raw); got > budget {
		t.Fatalf("compact management response still exceeds secure-boundary budget: size=%d budget=%d", got, budget)
	}
}

func TestTransferOpenRequestFitsSecureBoundaryBudget(t *testing.T) {
	cfg := gb28181service.DefaultServiceConfig()
	cfg.AuthToken = "lab-sec-boundary-token-10-196-57-191"
	svc := gb28181service.NewService(cfg, nil)
	svc.SetLocalNode(gb28181service.LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "10.196.57.191", SIPPort: 5060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 5060, PreferredTag: "up"})
	peer := gb28181service.PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.196.57.191:25060", CallbackAddr: "10.196.57.191:25060", Transport: "udp"}
	prepared := &PreparedRequest{RequestID: "exp-lan-secure-http-16888-get-1774754120435232300-2", TraceID: "trace-open", MappingID: "exp-lan-secure-http-16888", Mapping: Mapping{MappingID: "exp-lan-secure-http-16888", DeviceID: "31010900002000000002", Enabled: true, TargetBaseURL: "http://10.196.57.191:80"}, Method: http.MethodGet, TargetURL: mustParseWireBudgetURL(t, "http://10.196.57.191:80/"), Headers: http.Header{"X-Siptunnel-Mapping-Id": {"exp-lan-secure-http-16888"}}, CompactedHeaders: http.Header{"X-Siptunnel-Mapping-Id": {"exp-lan-secure-http-16888"}}}
	control := buildTransferOpenControl(prepared, 131072)
	packet, err := svc.BuildTunnelPacket(peer, control)
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	registry := transport.NewDefaultCodecRegistry()
	codec, ok := registry.Lookup(string(packet.Codec))
	if !ok {
		t.Fatalf("codec %s not found", packet.Codec)
	}
	raw, err := codec.Encode(transport.NewPacketEnvelopeMapper().ToEnvelope(packet))
	if err != nil {
		t.Fatalf("codec.Encode() error = %v", err)
	}
	budget := 1500 - 28 - 256
	if got := len(raw); got > budget {
		t.Fatalf("transfer-open request exceeds secure-boundary budget: size=%d budget=%d", got, budget)
	}
}

func mustParseWireBudgetURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", raw, err)
	}
	return u
}

func TestTransferOpenRequestUsesHeaderOnlyWirePayload(t *testing.T) {
	cfg := gb28181service.DefaultServiceConfig()
	cfg.AuthToken = "lab-sec-boundary-token-10-196-57-191"
	svc := gb28181service.NewService(cfg, nil)
	svc.SetLocalNode(gb28181service.LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "10.196.57.191", SIPPort: 5060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 5060, PreferredTag: "up"})
	peer := gb28181service.PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.196.57.191:25060", CallbackAddr: "10.196.57.191:25060", Transport: "udp"}
	prepared := &PreparedRequest{RequestID: "exp-lan-secure-http-16888-get-1774754120435232300-2", MappingID: "exp-lan-secure-http-16888", Mapping: Mapping{MappingID: "exp-lan-secure-http-16888", DeviceID: "31010900002000000002", Enabled: true, TargetBaseURL: "http://10.196.57.191:80"}, Method: http.MethodGet, TargetURL: mustParseWireBudgetURL(t, "http://10.196.57.191:80/"), Headers: http.Header{"X-Siptunnel-Mapping-Id": {"exp-lan-secure-http-16888"}}, CompactedHeaders: http.Header{"X-Siptunnel-Mapping-Id": {"exp-lan-secure-http-16888"}}}
	control := buildTransferOpenControl(prepared, 131072)
	packet, err := svc.BuildTunnelPacket(peer, control)
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	if len(packet.Payload) != 0 {
		t.Fatalf("expected header-only transfer-open payload, got %d bytes", len(packet.Payload))
	}
	if packet.Header("Content-Type") != "" {
		t.Fatalf("expected empty Content-Type for header-only transfer-open, got %q", packet.Header("Content-Type"))
	}
	if got := firstNonEmpty(packet.Header("X-HC-S"), packet.Header("X-HOS-Control-Tunnel-Stage")); got != tunnelStageRequestTransferOpen {
		t.Fatalf("compact control stage header = %q, want %q", got, tunnelStageRequestTransferOpen)
	}
}

func TestFallbackTransferSessionIDInjectedWhenAckHeadersMissing(t *testing.T) {
	control := gb28181profile.DeviceControl{RequestID: "exp-lan-secure-http-16888-get-1774758232072399200-1-xfer-open", TunnelStage: tunnelStageRequestTransferOpen}
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{transferTotalLengthHeader: {"4096"}}}
	fallback := fallbackTransferSessionID(control, resp)
	if strings.TrimSpace(fallback) == "" {
		t.Fatal("expected fallback session id")
	}
}
