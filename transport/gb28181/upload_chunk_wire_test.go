package gb28181

import (
	"context"
	"encoding/base64"
	"net/http"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestBuildTunnelPacketUploadChunkKeepsPayloadOnWire(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.SetLocalNode(LocalNode{NodeID: "up", DeviceID: "31010900002000000001", SIPIP: "10.0.0.1", SIPPort: 5060, Transport: "udp", ContactHost: "10.0.0.1", ContactPort: 5060, PreferredTag: "up"})
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.0.0.2:25060", CallbackAddr: "10.0.0.2:25060", Transport: "udp"}
	payload := []byte("hello-upload-chunk")
	packet, err := svc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-upload-0", DeviceID: peer.DeviceID, RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: "RequestUploadTransferChunk", BodyBase64: base64.StdEncoding.EncodeToString(payload), BodyContentType: "application/octet-stream", ContentLength: int64(len(payload)), BodyLength: int64(len(payload)), RequestMetadata: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-1"}, {Key: "X-HOS-Transfer-Offset", Value: "0"}, {Key: "X-HOS-Transfer-Length", Value: "18"}}})
	if err != nil {
		t.Fatalf("BuildTunnelPacket(upload chunk) error = %v", err)
	}
	if len(packet.Payload) == 0 {
		t.Fatal("expected upload chunk payload on wire, got empty payload")
	}
	parsed, err := gb28181profile.ParseDeviceControl(packet.Payload)
	if err != nil {
		t.Fatalf("ParseDeviceControl(payload) error = %v", err)
	}
	body, err := base64.StdEncoding.DecodeString(parsed.BodyBase64)
	if err != nil {
		t.Fatalf("decode parsed body: %v", err)
	}
	if string(body) != string(payload) {
		t.Fatalf("parsed payload = %q, want %q", string(body), string(payload))
	}
	if got := packet.Header("X-HOS-Transfer-Session-ID"); got != "sess-1" {
		t.Fatalf("transfer session header = %q", got)
	}
}

func TestUploadChunkInlineAckStillCompletesWaiter(t *testing.T) {
	upSvc := NewService(DefaultServiceConfig(), nil)
	upSvc.SetLocalNode(LocalNode{NodeID: "up", DeviceID: "31010900002000000001", SIPIP: "10.0.0.1", SIPPort: 5060, Transport: "udp", ContactHost: "10.0.0.1", ContactPort: 5060, PreferredTag: "up"})
	downSvc := NewService(DefaultServiceConfig(), nil)
	downSvc.SetLocalNode(LocalNode{NodeID: "down", DeviceID: "31010900002000000002", SIPIP: "10.0.0.2", SIPPort: 25060, Transport: "udp", ContactHost: "10.0.0.2", ContactPort: 25060, PreferredTag: "down"})
	upProc := NewPacketProcessor(upSvc, nil)
	downProc := NewPacketProcessor(downSvc, nil).WithTunnelExecution(&stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Ack-Offset", Value: "12"}}}}}, noopTunnelSender{})
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.0.0.2:25060", CallbackAddr: "10.0.0.2:25060", Transport: "udp"}
	requestID := "req-upload-inline"
	waitCh, release, err := upSvc.RegisterResponseWaiter(requestID)
	if err != nil {
		t.Fatalf("RegisterResponseWaiter() error = %v", err)
	}
	defer release()
	payload := []byte("hello-inline")
	packet, err := upSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: requestID, DeviceID: peer.DeviceID, RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: "RequestUploadTransferChunk", BodyBase64: base64.StdEncoding.EncodeToString(payload), BodyContentType: "application/octet-stream", ContentLength: int64(len(payload)), BodyLength: int64(len(payload)), RequestMetadata: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-1"}, {Key: "X-HOS-Transfer-Offset", Value: "0"}, {Key: "X-HOS-Transfer-Length", Value: "12"}}})
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	responses, err := downProc.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("downProc.Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("len(responses) = %d, want 1", len(responses))
	}
	if _, err := upProc.Handle(context.Background(), responses[0]); err != nil {
		t.Fatalf("upProc.Handle() error = %v", err)
	}
	select {
	case control := <-waitCh:
		if control.RequestID != requestID || control.TunnelStage != TunnelStageResponseEnd {
			t.Fatalf("unexpected control %+v", control)
		}
		if got := getHeaderValue(control.Headers, "X-HOS-Transfer-Ack-Offset"); got != "12" {
			t.Fatalf("ack offset = %q", got)
		}
	default:
		t.Fatal("expected inline upload chunk ack to wake waiter")
	}
}
