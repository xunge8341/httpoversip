package domain

import "time"

type PeerState struct {
	PeerNodeID         string    `json:"peer_node_id"`
	Enabled            bool      `json:"enabled"`
	RegistrationStatus string    `json:"registration_status"`
	HeartbeatStatus    string    `json:"heartbeat_status"`
	LastRegisterTime   time.Time `json:"last_register_time,omitempty"`
	LastHeartbeatTime  time.Time `json:"last_heartbeat_time,omitempty"`
	NextRetryTime      time.Time `json:"next_retry_time,omitempty"`
	LastFailureReason  string    `json:"last_failure_reason,omitempty"`
	BoundProxyMapCount int       `json:"bound_proxy_mapping_count"`
}
