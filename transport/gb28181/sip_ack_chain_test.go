package gb28181

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func newPacketProcessorChain() (*Service, *PacketProcessor, *PacketProcessor) {
	upSvc := NewService(DefaultServiceConfig(), nil)
	upSvc.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "10.196.57.191", SIPPort: 5060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 5060, PreferredTag: "up"})
	downSvc := NewService(DefaultServiceConfig(), nil)
	downSvc.SetLocalNode(LocalNode{NodeID: "downstream", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	upProc := NewPacketProcessor(upSvc, nil)
	downProc := NewPacketProcessor(downSvc, nil).WithTunnelExecution(&stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-static"}, {Key: "X-HOS-Transfer-Total-Length", Value: "26"}, {Key: "X-HOS-Transfer-Window-Bytes", Value: "131072"}}}}}, noopTunnelSender{})
	return upSvc, upProc, downProc
}

func TestSIPAckChainCompletesWaiterWithoutExtraMessagePacket(t *testing.T) {
	upSvc, upProc, downProc := newPacketProcessorChain()
	requestID := "req-chain-1"
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.196.57.191:25060", CallbackAddr: "10.196.57.191:25060", Transport: "udp"}
	request := gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: requestID, DeviceID: peer.DeviceID, RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: "RequestTransferOpen", RequestPath: "/video/demo.mp4"}
	waitCh, release, err := upSvc.RegisterResponseWaiter(requestID)
	if err != nil {
		t.Fatalf("RegisterResponseWaiter() error = %v", err)
	}
	defer release()
	packet, err := upSvc.BuildTunnelPacket(peer, request)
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
	if got := responses[0].Header(controlAckStageHeader); got != TunnelStageResponseEnd {
		t.Fatalf("control ack stage = %q", got)
	}
	if _, err := upProc.Handle(context.Background(), responses[0]); err != nil {
		t.Fatalf("upProc.Handle() error = %v", err)
	}
	select {
	case control := <-waitCh:
		if control.RequestID != requestID || control.TunnelStage != TunnelStageResponseEnd {
			t.Fatalf("unexpected control %+v", control)
		}
		if got := getHeaderValue(control.Headers, "X-HOS-Transfer-Session-ID"); got != "sess-static" {
			t.Fatalf("transfer session id = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiter timeout")
	}
}

func TestSIPAckChainHundredConcurrentWaiters(t *testing.T) {
	upSvc, upProc, downProc := newPacketProcessorChain()
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.196.57.191:25060", CallbackAddr: "10.196.57.191:25060", Transport: "udp"}
	const total = 100
	errCh := make(chan error, total)
	for i := 0; i < total; i++ {
		i := i
		go func() {
			requestID := fmt.Sprintf("req-chain-%03d", i)
			waitCh, release, err := upSvc.RegisterResponseWaiter(requestID)
			if err != nil {
				errCh <- err
				return
			}
			defer release()
			packet, err := upSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: requestID, DeviceID: peer.DeviceID, RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: "RequestTransferOpen", RequestPath: fmt.Sprintf("/video/demo-%03d.mp4", i)})
			if err != nil {
				errCh <- err
				return
			}
			responses, err := downProc.Handle(context.Background(), packet)
			if err != nil {
				errCh <- err
				return
			}
			if len(responses) != 1 {
				errCh <- fmt.Errorf("len(responses)=%d", len(responses))
				return
			}
			if _, err := upProc.Handle(context.Background(), responses[0]); err != nil {
				errCh <- err
				return
			}
			select {
			case control := <-waitCh:
				if control.RequestID != requestID || control.TunnelStage != TunnelStageResponseEnd {
					errCh <- fmt.Errorf("unexpected control %+v", control)
					return
				}
				errCh <- nil
			case <-time.After(3 * time.Second):
				errCh <- fmt.Errorf("waiter timeout %s", requestID)
			}
		}()
	}
	for i := 0; i < total; i++ {
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
	}
}


func TestTransferOpenInlineSIPAckCarriesPromotedHeaders(t *testing.T) {
	upSvc, _, downProc := newPacketProcessorChain()
	requestID := "req-chain-inline-promoted"
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.196.57.191:25060", CallbackAddr: "10.196.57.191:25060", Transport: "udp"}
	packet, err := upSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: requestID, DeviceID: peer.DeviceID, RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: "RequestTransferOpen", RequestPath: "/video/demo.mp4"})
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
	resp := responses[0]
	if got := resp.Header(controlAckStageHeader); got != TunnelStageResponseEnd {
		t.Fatalf("control ack stage = %q", got)
	}
	if got := resp.Header("X-HOS-Transfer-Session-ID"); got != "sess-static" {
		t.Fatalf("transfer session id header = %q", got)
	}
	if got := resp.Header("X-HOS-Transfer-Total-Length"); got != "26" {
		t.Fatalf("transfer total length header = %q", got)
	}
}


func TestControlOnlyTransferStageForcesSingleTransactionAck(t *testing.T) {
	upSvc := NewService(DefaultServiceConfig(), nil)
	upSvc.SetLocalNode(LocalNode{NodeID: "upstream", DeviceID: "31010900002000000001", SIPIP: "10.196.57.191", SIPPort: 5060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 5060, PreferredTag: "up"})
	downSvc := NewService(DefaultServiceConfig(), nil)
	downSvc.SetLocalNode(LocalNode{NodeID: "downstream", DeviceID: "31010900002000000002", SIPIP: "10.196.57.191", SIPPort: 25060, Transport: "udp", ContactHost: "10.196.57.191", ContactPort: 25060, PreferredTag: "down"})
	downProc := NewPacketProcessor(downSvc, nil).WithTunnelExecution(&stubTunnelRequestHandler{controls: []gb28181profile.DeviceControl{
		{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-static"}, {Key: "X-HOS-Transfer-Total-Length", Value: "26"}}},
		{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-shadow"}, {Key: "X-HOS-Transfer-Total-Length", Value: "26"}}},
	}}, noopTunnelSender{})
	peer := PeerState{DeviceID: "31010900002000000002", RemoteAddr: "10.196.57.191:25060", CallbackAddr: "10.196.57.191:25060", Transport: "udp"}
	packet, err := upSvc.BuildTunnelPacket(peer, gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-inline-only", DeviceID: peer.DeviceID, RelatedCode: "map-1", Method: http.MethodGet, TunnelStage: "RequestTransferOpen", RequestPath: "/video/demo.mp4"})
	if err != nil {
		t.Fatalf("BuildTunnelPacket() error = %v", err)
	}
	responses, err := downProc.Handle(context.Background(), packet)
	if err == nil {
		t.Fatalf("expected downProc.Handle() to reject multi-leg control response")
	}
	if len(responses) != 0 {
		t.Fatalf("len(responses) = %d, want 0", len(responses))
	}
}
