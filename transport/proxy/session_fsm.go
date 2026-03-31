package proxy

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

type ReliableSessionState string

const (
	ReliableSessionInit         ReliableSessionState = "INIT"
	ReliableSessionOpenSent     ReliableSessionState = "OPEN_SENT"
	ReliableSessionOpenAccepted ReliableSessionState = "OPEN_ACCEPTED"
	ReliableSessionEstablished  ReliableSessionState = "ESTABLISHED"
	ReliableSessionCloseSent    ReliableSessionState = "CLOSE_SENT"
	ReliableSessionClosed       ReliableSessionState = "CLOSED"
	ReliableSessionFailed       ReliableSessionState = "FAILED"
)

type ReliableSessionSnapshot struct {
	RequestID      string
	SessionID      string
	State          ReliableSessionState
	LastTransition time.Time
	LastError      string
}

type ReliableSessionFSM struct {
	mu             sync.Mutex
	requestID      string
	sessionID      string
	state          ReliableSessionState
	lastTransition time.Time
	lastError      string
}

func NewReliableSessionFSM(args ...string) *ReliableSessionFSM {
	fsm := &ReliableSessionFSM{state: ReliableSessionInit}
	if len(args) > 0 {
		fsm.requestID = strings.TrimSpace(args[0])
	}
	if len(args) > 1 {
		fsm.sessionID = strings.TrimSpace(args[1])
	}
	return fsm
}

func (f *ReliableSessionFSM) Snapshot() ReliableSessionSnapshot {
	if f == nil {
		return ReliableSessionSnapshot{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return ReliableSessionSnapshot{
		RequestID:      f.requestID,
		SessionID:      f.sessionID,
		State:          f.state,
		LastTransition: f.lastTransition,
		LastError:      f.lastError,
	}
}

func (f *ReliableSessionFSM) IsEstablishedOrBeyond() bool {
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state == ReliableSessionEstablished || f.state == ReliableSessionCloseSent || f.state == ReliableSessionClosed
}

func (f *ReliableSessionFSM) MarkOpenSent() error             { return f.transition(ReliableSessionOpenSent, nil) }
func (f *ReliableSessionFSM) MarkOpenAccepted() error         { return f.transition(ReliableSessionOpenAccepted, nil) }
func (f *ReliableSessionFSM) MarkFirstDataEstablished() error { return f.transition(ReliableSessionEstablished, nil) }
func (f *ReliableSessionFSM) MarkCloseSent() error            { return f.transition(ReliableSessionCloseSent, nil) }
func (f *ReliableSessionFSM) MarkClosed() error               { return f.transition(ReliableSessionClosed, nil) }
func (f *ReliableSessionFSM) MarkFailed(err error) error      { return f.transition(ReliableSessionFailed, err) }

func (f *ReliableSessionFSM) transition(to ReliableSessionState, cause error) error {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state == to {
		return nil
	}
	if !reliableSessionCanTransition(f.state, to) {
		return fmt.Errorf("invalid reliable session transition: %s -> %s", f.state, to)
	}
	f.state = to
	f.lastTransition = time.Now().UTC()
	if cause != nil {
		f.lastError = cause.Error()
	}
	return nil
}

func reliableSessionCanTransition(from, to ReliableSessionState) bool {
	if to == ReliableSessionFailed {
		return true
	}
	switch from {
	case "", ReliableSessionInit:
		return to == ReliableSessionOpenSent
	case ReliableSessionOpenSent:
		return to == ReliableSessionOpenAccepted || to == ReliableSessionEstablished || to == ReliableSessionCloseSent
	case ReliableSessionOpenAccepted:
		return to == ReliableSessionEstablished || to == ReliableSessionCloseSent
	case ReliableSessionEstablished:
		return to == ReliableSessionCloseSent || to == ReliableSessionClosed
	case ReliableSessionCloseSent:
		return to == ReliableSessionClosed
	case ReliableSessionClosed, ReliableSessionFailed:
		return false
	default:
		return false
	}
}
