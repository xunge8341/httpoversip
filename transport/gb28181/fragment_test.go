package gb28181

import (
	"strings"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestFragmentPlannerRoundTrip(t *testing.T) {
	planner := NewFragmentPlanner(FragmentationConfig{TargetRawChunkBytes: 64, MaxChunks: 32, MaxBodyBytes: 64 * 1024, EnableGzip: true, GzipMinPayloadBytes: 1})
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageRequest, RequestID: "req-1", Method: "POST", RequestPath: "/api/v1/upload", BodyBase64: strings.Repeat("a", 1024), BodyContentType: "application/octet-stream"}
	plan, err := planner.PlanRequest(control)
	if err != nil {
		t.Fatalf("plan request: %v", err)
	}
	if plan.Mode != "fragmented" {
		t.Fatalf("expected fragmented plan, got %s", plan.Mode)
	}
	store := NewFragmentStore(DefaultFragmentationConfig().ReassemblyTTL)
	if err := store.MergeStart("call-1", plan.Start); err != nil {
		t.Fatalf("merge start: %v", err)
	}
	for _, chunk := range plan.Chunks {
		if err := store.MergeChunk("call-1", chunk); err != nil {
			t.Fatalf("merge chunk: %v", err)
		}
	}
	assembled, err := store.Finalize("call-1", plan.Commit)
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if assembled.RequestID != control.RequestID {
		t.Fatalf("request id mismatch: %s", assembled.RequestID)
	}
}
