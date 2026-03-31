package proxy

import (
	"fmt"
	"time"
)

type TransferLifecycleState string

const (
	TransferLifecycleInit             TransferLifecycleState = "INIT"
	TransferLifecycleOpenSent         TransferLifecycleState = "OPEN_SENT"
	TransferLifecycleOpenAcked        TransferLifecycleState = "OPEN_ACKED"
	TransferLifecycleFirstDataPending TransferLifecycleState = "FIRST_DATA_PENDING"
	TransferLifecycleFirstDataReady   TransferLifecycleState = "FIRST_DATA_READY"
	TransferLifecycleStreaming        TransferLifecycleState = "STREAMING"
	TransferLifecycleEOFPending       TransferLifecycleState = "EOF_PENDING"
	TransferLifecycleBodyCopyFinished TransferLifecycleState = "BODY_COPY_FINISHED"
	TransferLifecycleCloseSent        TransferLifecycleState = "CLOSE_SENT"
	TransferLifecycleCloseAcked       TransferLifecycleState = "CLOSE_ACKED"
	TransferLifecycleFailed           TransferLifecycleState = "FAILED"
)

func canTransitionLifecycle(from, to TransferLifecycleState) bool {
	if to == TransferLifecycleFailed {
		return true
	}
	switch from {
	case "", TransferLifecycleInit:
		return to == TransferLifecycleOpenSent
	case TransferLifecycleOpenSent:
		return to == TransferLifecycleOpenAcked || to == TransferLifecycleFirstDataPending || to == TransferLifecycleFirstDataReady || to == TransferLifecycleStreaming || to == TransferLifecycleEOFPending || to == TransferLifecycleBodyCopyFinished || to == TransferLifecycleCloseSent
	case TransferLifecycleOpenAcked:
		return to == TransferLifecycleFirstDataPending || to == TransferLifecycleFirstDataReady || to == TransferLifecycleStreaming || to == TransferLifecycleEOFPending || to == TransferLifecycleBodyCopyFinished || to == TransferLifecycleCloseSent
	case TransferLifecycleFirstDataPending:
		return to == TransferLifecycleFirstDataReady || to == TransferLifecycleCloseSent
	case TransferLifecycleFirstDataReady:
		return to == TransferLifecycleStreaming || to == TransferLifecycleEOFPending || to == TransferLifecycleBodyCopyFinished || to == TransferLifecycleCloseSent
	case TransferLifecycleStreaming:
		return to == TransferLifecycleStreaming || to == TransferLifecycleEOFPending || to == TransferLifecycleBodyCopyFinished || to == TransferLifecycleCloseSent
	case TransferLifecycleEOFPending:
		return to == TransferLifecycleBodyCopyFinished || to == TransferLifecycleCloseSent
	case TransferLifecycleBodyCopyFinished:
		return to == TransferLifecycleCloseSent
	case TransferLifecycleCloseSent:
		return to == TransferLifecycleCloseAcked
	case TransferLifecycleCloseAcked, TransferLifecycleFailed:
		return false
	default:
		return false
	}
}

func (r *transferRuntime) transitionLifecycle(id string, to TransferLifecycleState) error {
	if r == nil || id == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.sessions[id]
	if item == nil {
		return nil
	}
	from := item.session.LifecycleState
	if from == to {
		item.session.LastActivityAt = time.Now().UTC()
		return nil
	}
	if !canTransitionLifecycle(from, to) {
		return fmt.Errorf("invalid lifecycle transition: %s -> %s", from, to)
	}
	now := time.Now().UTC()
	item.session.LifecycleState = to
	item.session.LastActivityAt = now
	item.session.LastProgressAt = now
	switch to {
	case TransferLifecycleFirstDataReady:
		item.session.FirstDataReadyAt = now
	case TransferLifecycleBodyCopyFinished:
		item.session.BodyCopyFinishedAt = now
	}
	return nil
}

func (r *transferRuntime) markOpenSent(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleOpenSent)
}
func (r *transferRuntime) markOpenAcked(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleOpenAcked)
}
func (r *transferRuntime) markFirstDataPending(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleFirstDataPending)
}
func (r *transferRuntime) markFirstDataReady(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleFirstDataReady)
}

func (r *transferRuntime) observeStreamProgress(id string, n int64) {
	if r == nil || id == "" || n <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if item := r.sessions[id]; item != nil {
		now := time.Now().UTC()
		item.session.BytesSent += n
		item.session.AckOffset += n
		if canTransitionLifecycle(item.session.LifecycleState, TransferLifecycleStreaming) {
			item.session.LifecycleState = TransferLifecycleStreaming
		}
		item.session.LastActivityAt = now
		item.session.LastProgressAt = now
	}
}

func (r *transferRuntime) markEOFPending(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleEOFPending)
}
func (r *transferRuntime) markBodyCopyFinished(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleBodyCopyFinished)
}
func (r *transferRuntime) markCloseSent(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleCloseSent)
}
func (r *transferRuntime) markCloseAcked(id string) error {
	return r.transitionLifecycle(id, TransferLifecycleCloseAcked)
}

func (r *transferRuntime) markFailed(id string, stage string, err error) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if item := r.sessions[id]; item != nil {
		now := time.Now().UTC()
		item.session.LifecycleState = TransferLifecycleFailed
		item.session.FailedStage = stage
		item.session.LastActivityAt = now
		item.session.LastProgressAt = now
		if err != nil {
			item.session.LastError = err.Error()
		}
	}
}
