package gb28181

import (
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestHandleInboundControlRecoversMissingDataWithFEC(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.FECEnabled = true
	cfg.FECDataShards = 3
	cfg.FECParityShards = 1
	cfg.Fragmentation.TargetRawChunkBytes = 64
	svc := NewService(cfg, nil)
	payload := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("stage9-fec-", 80)))
	plan, err := svc.PlanRequest(gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-fec", DeviceID: "34020000001320000001", TunnelStage: TunnelStageRequest, Method: "POST", RequestPath: "/fec", BodyBase64: payload})
	if err != nil {
		t.Fatalf("plan request: %v", err)
	}
	if plan.Mode != "fragmented" {
		t.Fatalf("expected fragmented plan, got %s", plan.Mode)
	}
	if _, done, err := svc.HandleInboundControl("call-fec", plan.Start); err != nil || done {
		t.Fatalf("merge start err=%v done=%v", err, done)
	}
	missingSent := false
	for _, chunk := range plan.Chunks {
		role := getHeaderValue(chunk.Headers, fecRoleHeader)
		if role != "parity" && !missingSent && chunk.ChunkIndex == 2 {
			missingSent = true
			continue
		}
		if _, done, err := svc.HandleInboundControl("call-fec", chunk); err != nil || done {
			t.Fatalf("merge chunk idx=%d role=%s err=%v done=%v", chunk.ChunkIndex, role, err, done)
		}
	}
	merged, done, err := svc.HandleInboundControl("call-fec", plan.Commit)
	if err != nil {
		t.Fatalf("finalize with fec: %v", err)
	}
	if !done {
		t.Fatalf("expected finalize done")
	}
	if merged.RequestPath != "/fec" || merged.Method != "POST" {
		t.Fatalf("unexpected merged control: %+v", merged)
	}
	if merged.BodyBase64 != payload {
		t.Fatalf("merged payload mismatch")
	}
}

func TestRuntimeStateRestoresReverseAndFragmentState(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultServiceConfig()
	cfg.RuntimeStatePath = filepath.Join(dir, "gb28181_state.json")
	cfg.Fragmentation.TargetRawChunkBytes = 64
	cfg.Fragmentation.ReassemblyTTL = time.Minute
	svc := NewService(cfg, nil)

	svc.UpsertReverseProxyIntent(ReverseProxyIntent{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001"})
	svc.StorePendingReverseRequest(PendingReverseRequest{IntentID: "intent-1", RequestID: "req-1", PeerDeviceID: "34020000001320000001", ResourceCode: "RES001", Controls: []gb28181profile.DeviceControl{{TunnelStage: TunnelStageRequest, RequestID: "req-1"}}})
	svc.StoreResponsePlan("req-1", []gb28181profile.DeviceControl{{TunnelStage: TunnelStageResponseEnd, RequestID: "req-1", IntentID: "intent-1", StatusCode: 200}})

	payload := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("persist-fragment-", 60)))
	plan, err := svc.PlanRequest(gb28181profile.DeviceControl{CmdType: "DeviceControl", RequestID: "req-persist", DeviceID: "34020000001320000001", TunnelStage: TunnelStageRequest, Method: "POST", RequestPath: "/persist", BodyBase64: payload})
	if err != nil {
		t.Fatalf("plan request: %v", err)
	}
	if _, _, err := svc.HandleInboundControl("call-persist", plan.Start); err != nil {
		t.Fatalf("merge start: %v", err)
	}
	if len(plan.Chunks) == 0 {
		t.Fatalf("expected chunks")
	}
	if _, _, err := svc.HandleInboundControl("call-persist", plan.Chunks[0]); err != nil {
		t.Fatalf("merge chunk: %v", err)
	}

	restored := NewService(cfg, nil)
	if len(restored.SnapshotReverseProxyIntents()) != 1 {
		t.Fatalf("reverse intents not restored")
	}
	if _, ok := restored.FindPendingReverseRequest("intent-1", "req-1"); !ok {
		t.Fatalf("pending reverse request not restored")
	}
	if controls, ok := restored.FindResponsePlan("req-1"); !ok || len(controls) != 1 {
		t.Fatalf("response plan not restored len=%d ok=%v", len(controls), ok)
	}
	for _, chunk := range plan.Chunks[1:] {
		if _, _, err := restored.HandleInboundControl("call-persist", chunk); err != nil {
			t.Fatalf("merge restored chunk idx=%d: %v", chunk.ChunkIndex, err)
		}
	}
	merged, done, err := restored.HandleInboundControl("call-persist", plan.Commit)
	if err != nil || !done {
		t.Fatalf("finalize restored err=%v done=%v", err, done)
	}
	if merged.RequestPath != "/persist" || merged.BodyBase64 != payload {
		t.Fatalf("unexpected restored merged control: %+v", merged)
	}
}

func TestAllowRepairHintUsesAdaptiveBudgetAndRoundLimit(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	svc.mu.Lock()
	svc.transactions["req-1"] = &TunnelTransaction{RequestID: "req-1", LongTransaction: true, RepairHintCount: 1, RepairRoundCount: 1}
	svc.mu.Unlock()
	if !svc.allowRepairHint("req-1") {
		t.Fatalf("expected adaptive budget to allow another repair round")
	}
	svc.mu.Lock()
	svc.transactions["req-1"].RepairRoundCount = svc.cfg.RepairMaxRoundsPerTxn
	svc.mu.Unlock()
	if svc.allowRepairHint("req-1") {
		t.Fatalf("expected round limit to stop further repair hints")
	}
	if svc.SnapshotReliability().RepairRoundLimitTotal == 0 {
		t.Fatalf("expected repair round limit metric increment")
	}
}
