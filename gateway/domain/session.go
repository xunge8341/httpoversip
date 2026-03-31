package domain

import "time"

type SessionStatus string

const (
	SessionPending   SessionStatus = "pending"
	SessionInviting  SessionStatus = "inviting"
	SessionRunning   SessionStatus = "running"
	SessionCompleted SessionStatus = "completed"
	SessionFailed    SessionStatus = "failed"
	SessionCanceled  SessionStatus = "canceled"
)

type Session struct {
	ID           string        `json:"id"`
	ResourceCode string        `json:"resource_code"`
	MappingID    string        `json:"mapping_id,omitempty"`
	LocalNodeID  string        `json:"local_node_id"`
	PeerNodeID   string        `json:"peer_node_id,omitempty"`
	DeviceID     string        `json:"device_id,omitempty"`
	Method       string        `json:"method,omitempty"`
	Path         string        `json:"path,omitempty"`
	ResponseMode ResponseMode  `json:"response_mode"`
	Status       SessionStatus `json:"status"`
	CallID       string        `json:"call_id,omitempty"`
	StartedAt    time.Time     `json:"started_at"`
	LastActiveAt time.Time     `json:"last_active_at"`
	LastError    string        `json:"last_error,omitempty"`
}
