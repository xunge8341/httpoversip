package proxy

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type countingTunnelExecutor struct{ calls int }

func (e *countingTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	e.calls++
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{transferSessionIDHeader: {"ts-1"}, transferTotalLengthHeader: {"16"}}}, nil
}

func (e *countingTunnelExecutor) ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	e.calls++
	return nil, errors.New("unexpected ExecuteIntent call")
}

func TestCompileTransferControlBudgetRejectsOversizedFrame(t *testing.T) {
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: gb28181service.TunnelStageResponseEnd, RequestID: "req-budget-1", Reason: strings.Repeat("x", 4096)}
	got := compileTransferControlBudget(control, 1500, 256, 28)
	if got.Allowed {
		t.Fatalf("expected oversized control to be rejected: %+v", got)
	}
}
