package proxy

import (
	"testing"
	"time"
)

func TestTunnelPlanWaitTimeoutUsesPhaseWindowInsteadOfWholeRequest(t *testing.T) {
	prepared := &PreparedRequest{
		RequestTimeout:        180 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		PendingWindow:         181500 * time.Millisecond,
		DeliveryDecision:      DeliveryDecision{LongTransaction: true},
	}
	got := tunnelPlanWaitTimeout(prepared)
	if got >= prepared.RequestTimeout {
		t.Fatalf("expected phase timeout shorter than request timeout, got %v", got)
	}
	if got < 15*time.Second {
		t.Fatalf("expected long transaction phase timeout floor, got %v", got)
	}
}

func TestTunnelPlanWaitTimeoutRespectsShortRequestCaps(t *testing.T) {
	prepared := &PreparedRequest{RequestTimeout: 6 * time.Second, ResponseHeaderTimeout: 5 * time.Second}
	if got := tunnelPlanWaitTimeout(prepared); got != 6*time.Second {
		t.Fatalf("expected capped timeout 6s, got %v", got)
	}
}
