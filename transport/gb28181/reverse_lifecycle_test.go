package gb28181

import (
	"context"
	"testing"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestStoreResponsePlanMarksReverseIntentResponseReady(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.UpsertReverseProxyIntent(ReverseProxyIntent{IntentID: "intent-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", RequestID: "req-1"})
	svc.StorePendingReverseRequest(PendingReverseRequest{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", Controls: []gb28181profile.DeviceControl{{TunnelStage: TunnelStageRequest, RequestID: "req-1", IntentID: "intent-1"}}})
	svc.StoreResponsePlan("req-1", []gb28181profile.DeviceControl{{TunnelStage: TunnelStageResponseEnd, RequestID: "req-1", IntentID: "intent-1", StatusCode: 200}})
	intent := svc.SnapshotReverseProxyIntents()[0]
	if intent.State != "response_ready" {
		t.Fatalf("intent state = %q, want response_ready", intent.State)
	}
	pending, ok := svc.FindPendingReverseRequest("intent-1", "req-1")
	if !ok {
		t.Fatalf("expected pending reverse request")
	}
	if pending.Status != "response_ready" {
		t.Fatalf("pending status = %q, want response_ready", pending.Status)
	}
}

func TestPacketProcessorRecordsReverseProxyResultOnResponse(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.UpsertReverseProxyIntent(ReverseProxyIntent{IntentID: "intent-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", RequestID: "req-1"})
	svc.StorePendingReverseRequest(PendingReverseRequest{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", Controls: []gb28181profile.DeviceControl{{TunnelStage: TunnelStageRequest, RequestID: "req-1", IntentID: "intent-1"}}})
	processor := NewPacketProcessor(svc, nil)
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "req-1", IntentID: "intent-1", RelatedCode: "resource.RES001", StatusCode: 201, Reason: "Created", BodyContentType: "application/json", ContentLength: 16}
	payload, err := gb28181profile.Marshal(control)
	if err != nil {
		t.Fatalf("marshal control: %v", err)
	}
	packet := &transport.Packet{Protocol: transport.ProtocolSIP, Codec: transport.CodecSIP, Profile: transport.ProfileGB28181, PeerAddr: "10.0.0.1:5060", Headers: map[string][]string{"Via": {"SIP/2.0/UDP 10.0.0.1:5060"}, "From": {"<sip:34020000002000000001@10.0.0.1>;tag=up"}, "To": {"<sip:34020000001320000001@10.0.0.20>"}, "Call-ID": {"call-resp"}, "CSeq": {"1 MESSAGE"}}, Payload: payload, Attrs: map[string]any{transport.AttrMessageType: "request", transport.AttrMethod: "MESSAGE", transport.AttrGB28181: gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", CmdType: "DeviceControl"}}}
	packet.EnsureInitialized()
	responses, err := processor.Handle(context.Background(), packet)
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if len(responses) != 1 {
		t.Fatalf("expected only 200 OK response, got %d packets", len(responses))
	}
	results := svc.SnapshotReverseProxyResults()
	if len(results) != 1 {
		t.Fatalf("reverse results = %d, want 1", len(results))
	}
	if results[0].StatusCode != 201 || results[0].Reason != "Created" {
		t.Fatalf("unexpected reverse result: %+v", results[0])
	}
	if _, ok := svc.FindPendingReverseRequest("intent-1", "req-1"); ok {
		t.Fatalf("pending reverse request should be removed after completion")
	}
	intent := svc.SnapshotReverseProxyIntents()[0]
	if intent.State != "completed" || intent.ResponseStatusCode != 201 {
		t.Fatalf("unexpected intent after completion: %+v", intent)
	}
}

func TestPruneExpiresReverseRuntimeState(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.ReverseRequestTTL = time.Second
	cfg.ReverseResultTTL = 2 * time.Second
	svc := NewService(cfg, nil)
	now := time.Now().UTC().Add(-5 * time.Second)
	svc.UpsertReverseProxyIntent(ReverseProxyIntent{IntentID: "intent-expire", RequestID: "req-expire", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001"})
	svc.StorePendingReverseRequest(PendingReverseRequest{IntentID: "intent-expire", RequestID: "req-expire", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", Controls: []gb28181profile.DeviceControl{{TunnelStage: TunnelStageRequest, RequestID: "req-expire"}}})
	svc.mu.Lock()
	pending := svc.pendingReverse["req-expire"]
	pending.UpdatedAt = now
	svc.pendingReverse["req-expire"] = pending
	intent := svc.reverseIntents["intent-expire"]
	intent.UpdatedAt = now
	svc.reverseIntents["intent-expire"] = intent
	svc.reverseResults["req-done"] = ReverseProxyResult{IntentID: "intent-done", RequestID: "req-done", CompletedAt: now, ReceivedAt: now}
	svc.mu.Unlock()
	svc.prune(time.Now().UTC())
	if _, ok := svc.FindPendingReverseRequest("intent-expire", "req-expire"); ok {
		t.Fatalf("expected pending reverse request to be pruned")
	}
	results := svc.SnapshotReverseProxyResults()
	if len(results) != 0 {
		t.Fatalf("expected reverse results to be pruned, got %d", len(results))
	}
	intents := svc.SnapshotReverseProxyIntents()
	if len(intents) != 1 {
		t.Fatalf("expected retained expired intent, got %d", len(intents))
	}
	if intents[0].State != "expired" {
		t.Fatalf("intent state = %q, want expired", intents[0].State)
	}
}
