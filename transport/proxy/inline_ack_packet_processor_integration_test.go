package proxy

import (
	"context"
	"net/http"
	"testing"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type noopTunnelSenderIntegration struct{}

func (noopTunnelSenderIntegration) EnqueueSend(context.Context, *transport.Packet) error { return nil }

type transferOpenProbeExecutorIntegration struct{}

func (transferOpenProbeExecutorIntegration) Execute(_ context.Context, prepared *PreparedRequest) (*http.Response, error) {
	switch prepared.Method {
	case http.MethodHead:
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Length": {"524288"}, "Accept-Ranges": {"bytes"}, "ETag": {"etag"}}, Body: http.NoBody}, nil
	case http.MethodGet:
		if prepared.Headers.Get("Range") != "" {
			return &http.Response{StatusCode: http.StatusPartialContent, Header: http.Header{"Content-Range": {"bytes 0-65535/524288"}, "Content-Length": {"65536"}}, Body: http.NoBody, ContentLength: 65536}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Length": {"524288"}, "Accept-Ranges": {"bytes"}}, Body: http.NoBody}, nil
	default:
		return &http.Response{StatusCode: http.StatusMethodNotAllowed, Body: http.NoBody}, nil
	}
}

func TestPacketProcessorUsesOnlySIPResponseForTransferManagementAck(t *testing.T) {
	downSvc := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	downSvc.SetLocalNode(gb28181service.LocalNode{NodeID: "down", DeviceID: "31010900002000000002", SIPIP: "10.0.0.2", SIPPort: 25060, Transport: "udp", ContactHost: "10.0.0.2", ContactPort: 25060, PreferredTag: "down"})
	downSvc.HandleRegister("31010900002000000001", "10.0.0.1:5060", "10.0.0.1:5060", "udp", time.Hour)
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "resource.lan.secure.http.16888", DeviceID: "31010900002000000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferOpenProbeExecutorIntegration{}, downSvc, DefaultOptions(), nil)
	proc := gb28181service.NewPacketProcessor(downSvc, nil).WithTunnelExecution(handler, noopTunnelSenderIntegration{})
	upSvc := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	upSvc.SetLocalNode(gb28181service.LocalNode{NodeID: "up", DeviceID: "31010900002000000001", SIPIP: "10.0.0.1", SIPPort: 5060, Transport: "udp", ContactHost: "10.0.0.1", ContactPort: 5060, PreferredTag: "up"})
	peer := gb28181service.PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.0.0.2:25060", CallbackAddr: "10.0.0.2:25060", Transport: "udp"}
	openControl := gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-open-intg", DeviceID: peer.DeviceID, RelatedCode: "resource.resource.lan.secure.http.16888", Method: http.MethodGet, TunnelStage: tunnelStageRequestTransferOpen, RequestPath: "/video/demo.mp4", RequestMetadata: rtpRequestMetadata()}
	packet, err := upSvc.BuildTunnelPacket(peer, openControl)
	if err != nil {
		t.Fatalf("BuildTunnelPacket(open) error=%v", err)
	}
	responses, err := proc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle(open) error=%v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("open expected 1 response only, got %d", len(responses))
	}
	sess := responses[0].Header(transferSessionIDHeader)
	if sess == "" {
		t.Fatalf("expected session id on SIP response")
	}
	closeControl := gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-close-intg", DeviceID: peer.DeviceID, RelatedCode: "resource.resource.lan.secure.http.16888", Method: http.MethodDelete, TunnelStage: tunnelStageRequestTransferClose, RequestMetadata: []gb28181profile.HeaderKV{{Key: transferSessionIDHeader, Value: sess}}}
	packet, err = upSvc.BuildTunnelPacket(peer, closeControl)
	if err != nil {
		t.Fatalf("BuildTunnelPacket(close) error=%v", err)
	}
	responses, err = proc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle(close) error=%v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("close expected 1 response only, got %d", len(responses))
	}
}

func TestPacketProcessorInlineTransferAckSIPResponseFitsSecureBoundaryBudget(t *testing.T) {
	cfg := gb28181service.DefaultServiceConfig()
	cfg.AuthToken = "lab-sec-boundary-token-10-196-57-191"
	downSvc := gb28181service.NewService(cfg, nil)
	downSvc.SetLocalNode(gb28181service.LocalNode{NodeID: "down", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	downSvc.HandleRegister("31010900002000000001", "10.196.57.191:5060", "10.196.57.191:5060", "udp", time.Hour)
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "resource.lan.secure.http.16888", DeviceID: "31010900002000000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferOpenProbeExecutorIntegration{}, downSvc, DefaultOptions(), nil)
	proc := gb28181service.NewPacketProcessor(downSvc, nil).WithTunnelExecution(handler, noopTunnelSenderIntegration{})
	upSvc := gb28181service.NewService(cfg, nil)
	upSvc.SetLocalNode(gb28181service.LocalNode{NodeID: "up", DeviceID: "31010900002000000001", SIPIP: "10.196.57.191", SIPPort: 5060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 5060, PreferredTag: "up"})
	peer := gb28181service.PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.196.57.191:25060", CallbackAddr: "10.196.57.191:25060", Transport: "udp"}
	openControl := gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-open-budget", DeviceID: peer.DeviceID, RelatedCode: "resource.resource.lan.secure.http.16888", Method: http.MethodGet, TunnelStage: tunnelStageRequestTransferOpen, RequestPath: "/video/demo.mp4", RequestMetadata: rtpRequestMetadata()}
	packet, err := upSvc.BuildTunnelPacket(peer, openControl)
	if err != nil {
		t.Fatalf("BuildTunnelPacket(open) error=%v", err)
	}
	responses, err := proc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle(open) error=%v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("expected 1 SIP response, got %d", len(responses))
	}
	registry := transport.NewDefaultCodecRegistry()
	codec, ok := registry.Lookup(string(responses[0].Codec))
	if !ok {
		t.Fatalf("codec %s not found", responses[0].Codec)
	}
	raw, err := codec.Encode(transport.NewPacketEnvelopeMapper().ToEnvelope(responses[0]))
	if err != nil {
		t.Fatalf("codec.Encode() error = %v", err)
	}
	budget := 1500 - 28 - 256
	if got := len(raw); got > budget {
		t.Fatalf("inline SIP ack exceeds secure-boundary budget: size=%d budget=%d", got, budget)
	}
	if got := responses[0].Header(transferSessionIDHeader); got == "" {
		t.Fatalf("expected promoted transfer session id on SIP response")
	}
}
