package proxy

import (
	"net/http"
	"testing"
)

func TestBuildTransferOpenControlWithRTPFitsStrictBudget(t *testing.T) {
	prepared := &PreparedRequest{
		RequestID:        "exp-lan-secure-http-16888-get-1774888800851448300-1",
		TraceID:          "trace-1",
		MappingID:        "exp-lan-secure-http-16888",
		Mapping:          Mapping{MappingID: "exp-lan.secure.http.16888", DeviceID: "31010900002000000002"},
		Method:           http.MethodGet,
		Headers:          http.Header{},
		CompactedHeaders: http.Header{},
	}
	control := buildTransferOpenControlWithRTP(prepared, 65536, rtpOpenAdvert{
		ListenIP:     "127.0.0.1",
		ListenPort:   20000,
		TransferID:   "ts-456f53a7aad8be71",
		PayloadBytes: 1200,
		Profile:      "filetransfer-v1",
	}, "ts-e6bd737cb005d5fa")
	result := compileTransferControlBudget(control, defaultTransferControlMTU, defaultTransferControlReserve, defaultTransferControlCodecOverhead)
	if !result.Allowed {
		t.Fatalf("budget rejected encoded=%d budget=%d reason=%s", result.EncodedSize, result.Budget, result.RejectReason)
	}
}
