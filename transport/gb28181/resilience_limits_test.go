package gb28181

import (
	"bytes"
	"encoding/base64"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestPullPendingReverseRequestHonorsMaxPulls(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.ReverseMaxPullsPerRequest = 1
	svc := NewService(cfg, nil)
	svc.UpsertReverseProxyIntent(ReverseProxyIntent{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001"})
	svc.StorePendingReverseRequest(PendingReverseRequest{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", Controls: []gb28181profile.DeviceControl{{TunnelStage: TunnelStageRequest, RequestID: "req-1", IntentID: "intent-1", RelatedCode: "resource.RES001"}}})
	if _, ok := svc.PullPendingReverseRequest("intent-1", "req-1"); !ok {
		t.Fatal("expected first reverse pull to succeed")
	}
	if _, ok := svc.PullPendingReverseRequest("intent-1", "req-1"); ok {
		t.Fatal("expected second reverse pull to be rejected")
	}
	intents := svc.SnapshotReverseProxyIntents()
	if len(intents) != 1 || intents[0].State != "pull_rejected" {
		t.Fatalf("unexpected reverse intents: %+v", intents)
	}
	reliability := svc.SnapshotReliability()
	if reliability.ReversePullRejectedTotal != 1 {
		t.Fatalf("ReversePullRejectedTotal = %d, want 1", reliability.ReversePullRejectedTotal)
	}
}

func TestLimitReplayControlsHonorsBudget(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.RepairMaxReplayChunksPerTxn = 2
	svc := NewService(cfg, nil)
	controls := []gb28181profile.DeviceControl{
		{TunnelStage: TunnelStageResponseChunk, RequestID: "req-1", ChunkIndex: 1},
		{TunnelStage: TunnelStageResponseChunk, RequestID: "req-1", ChunkIndex: 2},
		{TunnelStage: TunnelStageResponseChunk, RequestID: "req-1", ChunkIndex: 3},
		{TunnelStage: TunnelStageResponseEnd, RequestID: "req-1"},
	}
	limited := svc.limitReplayControls("req-1", controls)
	if got := countReplayChunks(limited); got != 2 {
		t.Fatalf("countReplayChunks(limited) = %d, want 2", got)
	}
	if limited[len(limited)-1].TunnelStage != TunnelStageResponseEnd {
		t.Fatalf("expected ResponseEnd to be preserved, got %+v", limited[len(limited)-1])
	}
	transactions := svc.SnapshotTunnelTransactions()
	if len(transactions) != 1 || transactions[0].RepairReplaySuppressed != 1 {
		t.Fatalf("unexpected transactions: %+v", transactions)
	}
	reliability := svc.SnapshotReliability()
	if reliability.RepairReplaySuppressedTotal != 1 {
		t.Fatalf("RepairReplaySuppressedTotal = %d, want 1", reliability.RepairReplaySuppressedTotal)
	}
}

func TestPlanRequestAnnotatesFECHeaders(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.FECEnabled = true
	cfg.FECDataShards = 4
	cfg.FECParityShards = 2
	cfg.Fragmentation.TargetRawChunkBytes = 128
	cfg.Fragmentation.SIPMessageBudgetBytes = 512
	cfg.Fragmentation.EnvelopeReserveBytes = 128
	svc := NewService(cfg, nil)
	payload := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("a"), 2048))
	plan, err := svc.PlanRequest(gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageRequest, RequestID: "req-fec", BodyBase64: payload, BodyContentType: "application/octet-stream"})
	if err != nil {
		t.Fatalf("PlanRequest() error = %v", err)
	}
	if plan == nil || plan.Mode != "fragmented" {
		t.Fatalf("expected fragmented plan, got %+v", plan)
	}
	if got := headerValue(plan.Start.Headers, fecEnabledHeader); got != "true" {
		t.Fatalf("FEC enabled header = %q, want true", got)
	}
	if got := headerValue(plan.Start.Headers, fecDataShardsHeader); got != "4" {
		t.Fatalf("FEC data shards header = %q, want 4", got)
	}
	if got := headerValue(plan.Start.Headers, fecParityShardsHeader); got != "2" {
		t.Fatalf("FEC parity shards header = %q, want 2", got)
	}
	reliability := svc.SnapshotReliability()
	if reliability.FECProtectedPlanTotal != 1 {
		t.Fatalf("FECProtectedPlanTotal = %d, want 1", reliability.FECProtectedPlanTotal)
	}
}

func headerValue(headers []gb28181profile.HeaderKV, key string) string {
	for _, item := range headers {
		if item.Key == key {
			return item.Value
		}
	}
	return ""
}
