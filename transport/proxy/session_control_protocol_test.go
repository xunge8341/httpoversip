package proxy

import "testing"

func TestBuildSessionOpenRequestIncludesStableSessionID(t *testing.T) {
	msg := buildSessionOpenRequest("req-1-xfer-open", 0)
	if msg.SessionID == "" {
		t.Fatal("expected stable session id")
	}
	if !msg.ImplicitEstablish {
		t.Fatal("expected implicit establish")
	}
	if msg.TotalLengthMode != sessionTotalLengthModeUnknown {
		t.Fatalf("total length mode=%q", msg.TotalLengthMode)
	}
}
