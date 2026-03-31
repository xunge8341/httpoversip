package gb28181

import (
	"sync"
	"time"
)

type adaptiveResilienceRuntime struct {
	mu          sync.Mutex
	window      time.Duration
	windowStart time.Time
	baseline    ReliabilitySnapshot
	pendingPeak int
	resultPeak  int
	activePeak  int
	initialized bool
}

func newAdaptiveResilienceRuntime(window time.Duration) *adaptiveResilienceRuntime {
	if window <= 0 {
		window = 30 * time.Second
	}
	return &adaptiveResilienceRuntime{window: window}
}

func (a *adaptiveResilienceRuntime) Observe(snapshot ReliabilitySnapshot, pendingTotal, resultTotal, activeTxn int, now time.Time) AdaptiveResilienceWindow {
	if a == nil {
		return AdaptiveResilienceWindow{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !a.initialized {
		a.initialized = true
		a.windowStart = now
		a.baseline = snapshot
		a.pendingPeak = pendingTotal
		a.resultPeak = resultTotal
		a.activePeak = activeTxn
		return AdaptiveResilienceWindow{WindowStart: now, WindowEnd: now, ReversePendingPeak: pendingTotal, ReverseResultPeak: resultTotal, ActiveTransactionPeak: activeTxn}
	}
	if now.Sub(a.windowStart) >= a.window {
		a.windowStart = now
		a.baseline = snapshot
		a.pendingPeak = pendingTotal
		a.resultPeak = resultTotal
		a.activePeak = activeTxn
		return AdaptiveResilienceWindow{WindowStart: now, WindowEnd: now, ReversePendingPeak: pendingTotal, ReverseResultPeak: resultTotal, ActiveTransactionPeak: activeTxn}
	}
	if pendingTotal > a.pendingPeak {
		a.pendingPeak = pendingTotal
	}
	if resultTotal > a.resultPeak {
		a.resultPeak = resultTotal
	}
	if activeTxn > a.activePeak {
		a.activePeak = activeTxn
	}
	return AdaptiveResilienceWindow{
		WindowStart:           a.windowStart,
		WindowEnd:             now,
		FragmentGapDelta:      deltaU64(snapshot.FragmentGapDetectedTotal, a.baseline.FragmentGapDetectedTotal),
		MissingChunkDelta:     deltaU64(snapshot.MissingChunkTotal, a.baseline.MissingChunkTotal),
		RepairFailureDelta:    deltaU64(snapshot.RepairFailureMissingTotal+snapshot.RepairFailureQuotaTotal+snapshot.RepairFailureConflictTotal+snapshot.RepairFailureDecodeTotal, a.baseline.RepairFailureMissingTotal+a.baseline.RepairFailureQuotaTotal+a.baseline.RepairFailureConflictTotal+a.baseline.RepairFailureDecodeTotal),
		RepairHintDelta:       deltaU64(snapshot.RepairHintReceivedTotal, a.baseline.RepairHintReceivedTotal),
		ReplaySuppressedDelta: deltaU64(snapshot.RepairReplaySuppressedTotal, a.baseline.RepairReplaySuppressedTotal),
		ReversePendingPeak:    a.pendingPeak,
		ReverseResultPeak:     a.resultPeak,
		ActiveTransactionPeak: a.activePeak,
	}
}

func deltaU64(current, baseline uint64) uint64 {
	if current <= baseline {
		return 0
	}
	return current - baseline
}
