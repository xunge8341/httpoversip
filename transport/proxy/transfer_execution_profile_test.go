package proxy

import (
	"testing"
	"time"
)

func TestResolveRTPExecutionProfileUsesExplicitTimeouts(t *testing.T) {
	svc := NewService(Options{TunnelDeliveryMode: "rtp", LocalMediaPortStart: 20000, LocalMediaPortEnd: 20010, RTPPayloadBytes: 1100, RTPOpenTimeout: 7 * time.Second, RTPFirstDataTimeout: 9 * time.Second, RTPIdleTimeout: 11 * time.Second, RTPBodyCopyTimeout: 40 * time.Second}, nil, nil, nil)
	prepared := &PreparedRequest{RequestTimeout: 45 * time.Second, PendingWindow: 41 * time.Second}
	profile := svc.resolveRTPExecutionProfile(prepared)
	if got, want := profile.OpenTimeout, 7*time.Second; got != want {
		t.Fatalf("OpenTimeout = %v, want %v", got, want)
	}
	if got, want := profile.FirstDataTimeout, 9*time.Second; got != want {
		t.Fatalf("FirstDataTimeout = %v, want %v", got, want)
	}
	if got, want := profile.IdleTimeout, 11*time.Second; got != want {
		t.Fatalf("IdleTimeout = %v, want %v", got, want)
	}
	if got, want := profile.BodyCopyTimeout, 40*time.Second; got != want {
		t.Fatalf("BodyCopyTimeout = %v, want %v", got, want)
	}
}

func TestResolveRTPExecutionProfileAppliesPendingWindowCap(t *testing.T) {
	svc := NewService(Options{TunnelDeliveryMode: "rtp", LocalMediaPortStart: 20000, LocalMediaPortEnd: 20010, RTPOpenTimeout: 8 * time.Second, RTPIdleTimeout: 4 * time.Second, RTPBodyCopyTimeout: 30 * time.Second}, nil, nil, nil)
	prepared := &PreparedRequest{RequestTimeout: 5 * time.Second, PendingWindow: 6 * time.Second}
	profile := svc.resolveRTPExecutionProfile(prepared)
	if got, want := profile.OpenTimeout, 5*time.Second; got != want {
		t.Fatalf("OpenTimeout = %v, want %v", got, want)
	}
	if got, want := profile.BodyCopyTimeout, 8*time.Second; got != want {
		t.Fatalf("BodyCopyTimeout = %v, want %v", got, want)
	}
}

func TestValidateRTPRemoteSession(t *testing.T) {
	if err := validateRTPRemoteSession(remoteTransferSession{ID: "session-1", DeliveryFamily: "rtp", RTPTransferID: "rtp-1", RTPPayloadBytes: 1200, RTPProfile: "filetransfer-v1"}); err != nil {
		t.Fatalf("validateRTPRemoteSession() error = %v", err)
	}
	if err := validateRTPRemoteSession(remoteTransferSession{ID: "session-1", DeliveryFamily: "inline"}); err == nil {
		t.Fatal("expected non-rtp open ack to be rejected")
	}
}
