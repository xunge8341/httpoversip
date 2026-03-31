package gb28181

import (
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestValidateTunnelPlanResponseAcceptsDerivableTransferSessionID(t *testing.T) {
	request := gb28181profile.DeviceControl{TunnelStage: "RequestTransferOpen", RequestID: "exp-lan-secure-http-16888-get-1774783818764653700-1-xfer-open"}
	response := gb28181profile.DeviceControl{TunnelStage: TunnelStageResponseEnd, StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Total-Length", Value: "123456"}}}
	if err := validateTunnelPlanResponse(request, response); err != nil {
		t.Fatalf("validateTunnelPlanResponse() error = %v", err)
	}
	if got := derivedTransferSessionID(request, response); got == "" {
		t.Fatalf("derivedTransferSessionID() returned empty")
	}
}
