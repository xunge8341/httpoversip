package gb28181

import (
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestStorePendingReverseRequestIdempotentConflict(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	first, state, err := svc.StorePendingReverseRequestIdempotent(PendingReverseRequest{
		IntentID:      "intent-1",
		RequestID:     "req-1",
		PeerDeviceID:  "34020000001320000001",
		ResourceCode:  "RES001",
		RequestDigest: "digest-a",
		Controls:      []gb28181profile.DeviceControl{{TunnelStage: TunnelStageRequest, RequestID: "req-1"}},
	})
	if err != nil || state != "created" {
		t.Fatalf("first store state=%q err=%v", state, err)
	}
	if _, state, err := svc.StorePendingReverseRequestIdempotent(PendingReverseRequest{
		IntentID:      "intent-1",
		RequestID:     "req-1",
		PeerDeviceID:  "34020000001320000001",
		ResourceCode:  "RES001",
		RequestDigest: "digest-a",
	}); err != nil || state != "duplicate" {
		t.Fatalf("duplicate store state=%q err=%v", state, err)
	}
	if got, state, err := svc.StorePendingReverseRequestIdempotent(PendingReverseRequest{
		IntentID:      "intent-1",
		RequestID:     "req-1",
		PeerDeviceID:  "34020000001320000001",
		ResourceCode:  "RES001",
		RequestDigest: "digest-b",
	}); err == nil || state != "conflict" || got.RequestID != first.RequestID {
		t.Fatalf("expected conflict, got state=%q err=%v item=%+v", state, err, got)
	}
}

func TestSnapshotResilienceGovernanceEscalatesWeakNetwork(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.FECEnabled = false
	cfg.FECParityShards = 2
	svc := NewService(cfg, nil)
	svc.reliability.observeGap([]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	snapshot := svc.SnapshotResilienceGovernance()
	if snapshot.Mode == "normal" {
		t.Fatalf("expected non-normal mode, got %+v", snapshot)
	}
	if !snapshot.EffectivePolicy.FECEnabled {
		t.Fatalf("expected effective policy to enable FEC under weak network: %+v", snapshot.EffectivePolicy)
	}
}

func TestFindTraceBundleLinksReverseOperationAndTransaction(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.UpsertReverseProxyIntent(ReverseProxyIntent{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", State: "request_cached"})
	svc.StorePendingReverseRequest(PendingReverseRequest{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", Controls: []gb28181profile.DeviceControl{{TunnelStage: TunnelStageRequest, RequestID: "req-1", IntentID: "intent-1"}}})
	svc.beginTunnelTransaction("req-1", PeerState{DeviceID: "34020000001320000001"}, &FragmentPlan{Mode: "inline", Control: gb28181profile.DeviceControl{RequestID: "req-1"}}, 0)
	bundle, ok := svc.FindTraceBundle("req-1")
	if !ok {
		t.Fatalf("expected trace bundle")
	}
	if bundle.Operation == nil || bundle.Operation.RequestID != "req-1" {
		t.Fatalf("unexpected operation: %+v", bundle.Operation)
	}
	if bundle.Transaction == nil || bundle.Transaction.RequestID != "req-1" {
		t.Fatalf("unexpected transaction: %+v", bundle.Transaction)
	}
}
