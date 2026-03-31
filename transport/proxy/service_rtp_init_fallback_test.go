package proxy

import "testing"

func TestRTPInitializationFallbackIsDisabled(t *testing.T) {
	if isRTPInitializationFallbackEligible(assertErr("open_timeout: context deadline exceeded")) {
		t.Fatal("expected init fallback disabled under single-path RTP")
	}
}
