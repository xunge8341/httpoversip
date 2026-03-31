package gb28181

import (
	"fmt"
	"sort"
	"strings"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type TunnelTransaction struct {
	RequestID              string    `json:"request_id"`
	DeviceID               string    `json:"device_id"`
	CallID                 string    `json:"call_id"`
	RequestMode            string    `json:"request_mode"`
	ResponseMode           string    `json:"response_mode"`
	Stage                  string    `json:"stage"`
	RequestBytes           int64     `json:"request_bytes"`
	ResponseBytes          int64     `json:"response_bytes"`
	ChunkTotal             int       `json:"chunk_total"`
	KeepaliveCount         int       `json:"keepalive_count"`
	RepairHintCount        int       `json:"repair_hint_count"`
	RepairResendCount      int       `json:"repair_resend_count"`
	RepairReplaySuppressed int       `json:"repair_replay_suppressed"`
	RepairRoundCount       int       `json:"repair_round_count"`
	RepairFailureClass     string    `json:"repair_failure_class,omitempty"`
	LastMissingChunks      string    `json:"last_missing_chunks,omitempty"`
	StartedAt              time.Time `json:"started_at"`
	UpdatedAt              time.Time `json:"updated_at"`
	CompletedAt            time.Time `json:"completed_at,omitempty"`
	StatusCode             int       `json:"status_code,omitempty"`
	LastError              string    `json:"last_error,omitempty"`
	LastReason             string    `json:"last_reason,omitempty"`
	LongTransaction        bool      `json:"long_transaction"`
	PendingWindowMS        int       `json:"pending_window_ms,omitempty"`
}

func (s *Service) beginTunnelTransaction(requestID string, peer PeerState, plan *FragmentPlan, waitTimeout time.Duration) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	now := time.Now().UTC()
	item := &TunnelTransaction{
		RequestID:       requestID,
		DeviceID:        strings.TrimSpace(peer.DeviceID),
		CallID:          strings.TrimSpace(plan.Control.RequestID),
		RequestMode:     strings.TrimSpace(plan.Mode),
		ResponseMode:    strings.TrimSpace(plan.Control.ResponseMode),
		Stage:           "created",
		RequestBytes:    plan.Control.ContentLength,
		ChunkTotal:      len(plan.Chunks),
		StartedAt:       now,
		UpdatedAt:       now,
		LongTransaction: waitTimeout >= 15*time.Second || plan.Control.PendingWindowMS >= 15000,
		PendingWindowMS: plan.Control.PendingWindowMS,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.transactions == nil {
		s.transactions = map[string]*TunnelTransaction{}
	}
	s.transactions[requestID] = item
}

func (s *Service) markTunnelTransactionStage(requestID, stage string, control gb28181profile.DeviceControl) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.transactions[requestID]
	if item == nil {
		item = &TunnelTransaction{RequestID: requestID, StartedAt: time.Now().UTC()}
		s.transactions[requestID] = item
	}
	item.Stage = strings.TrimSpace(stage)
	item.UpdatedAt = time.Now().UTC()
	if control.ChunkTotal > item.ChunkTotal {
		item.ChunkTotal = control.ChunkTotal
	}
	if control.BodyLength > 0 && strings.HasPrefix(strings.TrimSpace(control.TunnelStage), "Response") {
		item.ResponseBytes = control.BodyLength
	}
	if control.StatusCode > 0 {
		item.StatusCode = control.StatusCode
	}
	if strings.TrimSpace(control.Reason) != "" {
		item.LastReason = strings.TrimSpace(control.Reason)
	}
}

func (s *Service) markTunnelTransactionKeepalive(requestID string) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if item := s.transactions[requestID]; item != nil {
		item.KeepaliveCount++
		item.Stage = "wait_keepalive"
		item.UpdatedAt = time.Now().UTC()
	}
}

func (s *Service) completeTunnelTransaction(requestID string, response *gb28181profile.DeviceControl) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.transactions[requestID]
	if item == nil {
		return
	}
	item.Stage = "completed"
	item.UpdatedAt = time.Now().UTC()
	item.CompletedAt = item.UpdatedAt
	if response != nil {
		if response.BodyLength > 0 {
			item.ResponseBytes = response.BodyLength
		}
		if response.StatusCode > 0 {
			item.StatusCode = response.StatusCode
		}
		item.LastReason = firstNonEmptyString(strings.TrimSpace(response.Reason), item.LastReason)
	}
}

func (s *Service) failTunnelTransaction(requestID string, err error) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.transactions[requestID]
	if item == nil {
		item = &TunnelTransaction{RequestID: requestID, StartedAt: time.Now().UTC()}
		s.transactions[requestID] = item
	}
	item.Stage = "failed"
	item.UpdatedAt = time.Now().UTC()
	item.CompletedAt = item.UpdatedAt
	if err != nil {
		item.LastError = err.Error()
		item.LastReason = err.Error()
	}
}

func (s *Service) markTunnelTransactionRepairHint(requestID string, missing []int, stage string) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.transactions[requestID]
	if item == nil {
		item = &TunnelTransaction{RequestID: requestID, StartedAt: time.Now().UTC()}
		s.transactions[requestID] = item
	}
	item.RepairHintCount++
	item.RepairRoundCount++
	item.RepairFailureClass = "missing_chunks"
	item.Stage = strings.TrimSpace(stage)
	item.LastMissingChunks = chunkIndexesToCSV(missing)
	item.UpdatedAt = time.Now().UTC()
}

func (s *Service) markTunnelTransactionRepairResend(requestID string, chunks []int) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.transactions[requestID]
	if item == nil {
		item = &TunnelTransaction{RequestID: requestID, StartedAt: time.Now().UTC()}
		s.transactions[requestID] = item
	}
	item.RepairResendCount += len(normalizeChunkIndexes(chunks))
	item.Stage = "repair_resend"
	item.LastMissingChunks = chunkIndexesToCSV(chunks)
	item.UpdatedAt = time.Now().UTC()
}

func (s *Service) markTunnelTransactionRepairReplaySuppressed(requestID string, chunks int) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	if chunks < 0 {
		chunks = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.transactions[requestID]
	if item == nil {
		item = &TunnelTransaction{RequestID: requestID, StartedAt: time.Now().UTC()}
		s.transactions[requestID] = item
	}
	item.RepairReplaySuppressed += chunks
	item.Stage = "repair_replay_suppressed"
	item.UpdatedAt = time.Now().UTC()
}

func (s *Service) markTunnelTransactionRepairFailure(requestID, class string, err error) {
	if s == nil {
		return
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.transactions[requestID]
	if item == nil {
		item = &TunnelTransaction{RequestID: requestID, StartedAt: time.Now().UTC()}
		s.transactions[requestID] = item
	}
	item.RepairFailureClass = strings.TrimSpace(class)
	item.Stage = "repair_failed"
	item.UpdatedAt = time.Now().UTC()
	if err != nil {
		item.LastError = err.Error()
		item.LastReason = err.Error()
	}
}

func (s *Service) SnapshotTunnelTransactions() []TunnelTransaction {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TunnelTransaction, 0, len(s.transactions))
	for _, item := range s.transactions {
		if item != nil {
			out = append(out, *item)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

func (s *Service) pruneTransactions(now time.Time) {
	if s == nil {
		return
	}
	cutoff := s.cfg.Fragmentation.ReassemblyTTL
	if cutoff <= 0 {
		cutoff = 45 * time.Second
	}
	for requestID, item := range s.transactions {
		if item == nil || now.Sub(item.UpdatedAt) > cutoff*2 {
			delete(s.transactions, requestID)
		}
	}
}

func (t *TunnelTransaction) String() string {
	if t == nil {
		return ""
	}
	return fmt.Sprintf("request=%s stage=%s status=%d", t.RequestID, t.Stage, t.StatusCode)
}
