package gb28181

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestAdaptivePolicyShrinksChunkBudgetUnderWeakNetwork(t *testing.T) {
	cfg := DefaultServiceConfig()
	cfg.FECParityShards = 2
	cfg.FECEnabled = false
	cfg.AdaptiveWindow = time.Minute
	svc := NewService(cfg, nil)

	// Establish adaptive baseline first.
	_ = svc.SnapshotResilienceGovernance()

	svc.reliability.observeGap([]int{1, 2, 3, 4})
	svc.reliability.observeGap([]int{5, 6, 7, 8})
	svc.reliability.observeRepairReplaySuppressed(6)

	policy := svc.effectiveResiliencePolicy()
	if policy.Mode == "normal" {
		t.Fatalf("expected adaptive mode to leave normal after recent gaps")
	}
	if policy.TargetRawChunkBytes >= cfg.Fragmentation.TargetRawChunkBytes {
		t.Fatalf("expected adaptive target chunk bytes to shrink, got=%d base=%d", policy.TargetRawChunkBytes, cfg.Fragmentation.TargetRawChunkBytes)
	}
	if !policy.FECEnabled {
		t.Fatalf("expected adaptive policy to enable FEC under weak network")
	}

	control := gb28181profile.DeviceControl{
		RequestID:    "adaptive-req",
		TunnelStage:  TunnelStageRequest,
		BodyBase64:   base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 4096))),
		BodyEncoding: "identity",
	}
	plan, err := svc.PlanRequest(control)
	if err != nil {
		t.Fatalf("PlanRequest returned error: %v", err)
	}
	if plan == nil || plan.Mode != "fragmented" {
		t.Fatalf("expected fragmented plan, got %#v", plan)
	}
	if len(plan.Chunks) < 2 {
		t.Fatalf("expected multiple chunks under adaptive fragmentation, got=%d", len(plan.Chunks))
	}
	hasFEC := false
	for _, item := range plan.Start.Headers {
		if strings.EqualFold(item.Key, fecEnabledHeader) && strings.EqualFold(item.Value, "true") {
			hasFEC = true
			break
		}
	}
	if !hasFEC {
		t.Fatalf("expected FEC headers to be applied to fragmented plan")
	}
}

func TestSnapshotResilienceGovernanceCarriesAdaptiveWindow(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	_ = svc.SnapshotResilienceGovernance()
	svc.reliability.observeGap([]int{1, 2})
	svc.reliability.observeRepairHintReceived()
	gov := svc.SnapshotResilienceGovernance()
	if gov.AdaptiveWindow.WindowEnd.IsZero() {
		t.Fatalf("expected adaptive window end to be populated")
	}
	if gov.AdaptiveWindow.FragmentGapDelta == 0 {
		t.Fatalf("expected recent fragment gap delta to be tracked")
	}
}
