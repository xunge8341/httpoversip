package hostbuilder

import "testing"

func TestBuildChannelOptionsIncludesBoundaryReserve(t *testing.T) {
	options := Options{}
	options.Channel.MTU = 1500
	options.RuntimeConfig.Transport.BoundaryAppendReserveBytes = 256

	got := buildChannelOptions(options)
	if got.BoundaryAppendReserveBytes != 256 {
		t.Fatalf("BoundaryAppendReserveBytes = %d, want 256", got.BoundaryAppendReserveBytes)
	}
}

func TestBuildGB28181ServiceConfigAddsBoundaryReserveToEnvelopeBudget(t *testing.T) {
	options := Options{}
	options.Proxy.TunnelInlineBudgetBytes = 1200
	options.Proxy.TunnelEnvelopeReserveBytes = 320
	options.Proxy.FragmentTargetBytes = 640
	options.RuntimeConfig.Transport.BoundaryAppendReserveBytes = 256

	cfg := buildGB28181ServiceConfig(options)
	if got, want := cfg.Fragmentation.EnvelopeReserveBytes, 576; got != want {
		t.Fatalf("EnvelopeReserveBytes = %d, want %d", got, want)
	}
	if got, want := cfg.Fragmentation.SIPMessageBudgetBytes, 1520; got != want {
		t.Fatalf("SIPMessageBudgetBytes = %d, want %d", got, want)
	}
}

func TestEffectiveBoundaryAppendReserveBytesClampsNegative(t *testing.T) {
	options := Options{}
	options.RuntimeConfig.Transport.BoundaryAppendReserveBytes = -1
	if got := effectiveBoundaryAppendReserveBytes(options); got != 0 {
		t.Fatalf("effectiveBoundaryAppendReserveBytes() = %d, want 0", got)
	}
}
