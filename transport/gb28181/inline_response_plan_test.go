package gb28181

import (
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	"testing"
)

func TestPlanResponseHonorsInlineMode(t *testing.T) {
	svc := NewService(DefaultServiceConfig(), nil)
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: TunnelStageResponseEnd, RequestID: "req-inline", ResponseMode: "inline", BodyBase64: "QUFBQQ==", ContentLength: 4, BodyLength: 4}
	plan, err := svc.PlanResponse(control)
	if err != nil {
		t.Fatalf("PlanResponse() error = %v", err)
	}
	if plan == nil || plan.Mode != "inline" {
		t.Fatalf("expected inline plan, got %+v", plan)
	}
}
