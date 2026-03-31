package gb28181

import (
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	"testing"
)

func TestNormalizeTunnelPlanResponseBackfillsTransferTotalLengthFromRequestQuery(t *testing.T) {
	req := gb28181profile.DeviceControl{TunnelStage: "RequestTransferOpen", RequestID: "req-1-xfer-open", RequestPath: "/download/random", RawQuery: "bytes=57344"}
	resp := gb28181profile.DeviceControl{TunnelStage: TunnelStageResponseEnd, StatusCode: 200, Headers: []gb28181profile.HeaderKV{{Key: "X-HOS-Transfer-Session-ID", Value: "sess-1"}}}
	norm := normalizeTunnelPlanResponse(req, resp)
	if got := controlHeaderValue(norm, "X-HOS-Transfer-Total-Length"); got != "57344" {
		t.Fatalf("transfer total length=%q", got)
	}
}
