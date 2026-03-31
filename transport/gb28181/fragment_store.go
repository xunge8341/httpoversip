package gb28181

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type FragmentMissingError struct {
	RequestID string
	Missing   []int
}

func (e *FragmentMissingError) Error() string {
	if e == nil {
		return "fragment missing"
	}
	return fmt.Sprintf("fragment chunk missing request_id=%s indexes=%s", e.RequestID, chunkIndexesToCSV(e.Missing))
}

type FragmentAssemblySnapshot struct {
	CallID         string    `json:"call_id"`
	RequestID      string    `json:"request_id"`
	ChunkTotal     int       `json:"chunk_total"`
	ReceivedChunks int       `json:"received_chunks"`
	MissingChunks  []int     `json:"missing_chunks,omitempty"`
	StoredBytes    int64     `json:"stored_bytes"`
	Duplicates     int       `json:"duplicates"`
	UpdatedAt      time.Time `json:"updated_at,omitempty"`
}

type FragmentStore struct {
	mu           sync.Mutex
	ttl          time.Duration
	items        map[string]*RequestFragmentState
	maxItems     int
	maxBytes     int64
	currentBytes int64
	rejections   uint64
	evictions    uint64
}

func NewFragmentStore(ttl time.Duration) *FragmentStore {
	if ttl <= 0 {
		ttl = DefaultFragmentationConfig().ReassemblyTTL
	}
	return &FragmentStore{ttl: ttl, items: map[string]*RequestFragmentState{}}
}
func (s *FragmentStore) WithLimits(maxItems int, maxBytes int64) *FragmentStore {
	if s == nil {
		return nil
	}
	s.maxItems, s.maxBytes = maxItems, maxBytes
	return s
}
func (s *FragmentStore) Snapshot() FragmentStoreStats {
	if s == nil {
		return FragmentStoreStats{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return FragmentStoreStats{ActiveRequests: len(s.items), FragmentBytes: s.currentBytes, Rejections: s.rejections, Evictions: s.evictions}
}
func (s *FragmentStore) SnapshotAssemblies() []FragmentAssemblySnapshot {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]FragmentAssemblySnapshot, 0, len(s.items))
	for key, item := range s.items {
		if item == nil {
			continue
		}
		callID := key
		if idx := strings.Index(key, "/"); idx >= 0 {
			callID = key[:idx]
		}
		out = append(out, FragmentAssemblySnapshot{CallID: callID, RequestID: item.RequestID, ChunkTotal: item.ChunkTotal, ReceivedChunks: len(item.Chunks), MissingChunks: item.missingChunks(), StoredBytes: item.StoredBytes, Duplicates: item.Duplicates, UpdatedAt: item.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}
func (s *FragmentStore) MissingChunks(callID, requestID string) []int {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.items[s.key(callID, requestID)]
	if state == nil {
		return nil
	}
	return state.missingChunks()
}
func (s *FragmentStore) MergeStart(callID string, control gb28181profile.DeviceControl) error {
	if s == nil {
		return fmt.Errorf("nil fragment store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return fmt.Errorf("missing request id")
	}
	if control.BodyLength < 0 {
		return fmt.Errorf("invalid body length %d", control.BodyLength)
	}
	if control.ChunkTotal <= 0 {
		return fmt.Errorf("invalid chunk total %d", control.ChunkTotal)
	}
	now := time.Now().UTC()
	s.cleanupExpiredLocked(now)
	key := s.key(callID, requestID)
	if state := s.items[key]; state != nil {
		if !state.matches(control) {
			return fmt.Errorf("fragment start conflict request_id=%s", requestID)
		}
		state.UpdatedAt = now
		return nil
	}
	if s.maxItems > 0 && len(s.items) >= s.maxItems {
		s.rejections++
		return fmt.Errorf("fragment store request quota exceeded max_active_requests=%d", s.maxItems)
	}
	state := &RequestFragmentState{RequestID: requestID, PayloadLength: control.BodyLength, ChunkTotal: control.ChunkTotal, PayloadSHA256: strings.TrimSpace(control.BodySHA256), PayloadEncoding: strings.ToLower(strings.TrimSpace(control.BodyEncoding)), Chunks: map[int][]byte{}, CreatedAt: now, UpdatedAt: now}
	state.FECEnabled = strings.EqualFold(getHeaderValue(control.Headers, fecEnabledHeader), "true")
	state.FECDataShards = parseHeaderInt(control.Headers, fecDataShardsHeader)
	state.FECParityShards = parseHeaderInt(control.Headers, fecParityShardsHeader)
	state.FECProtectedChunks = parseHeaderInt(control.Headers, fecProtectedChunksHeader)
	if state.FECEnabled {
		state.ParityGroups = map[int][][]byte{}
	}
	s.items[key] = state
	return nil
}
func (s *FragmentStore) MergeChunk(callID string, control gb28181profile.DeviceControl) error {
	if s == nil {
		return fmt.Errorf("nil fragment store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return fmt.Errorf("missing request id")
	}
	if control.ChunkIndex <= 0 || control.ChunkTotal <= 0 {
		return fmt.Errorf("invalid chunk index=%d total=%d", control.ChunkIndex, control.ChunkTotal)
	}
	body, err := base64.StdEncoding.DecodeString(strings.TrimSpace(control.BodyBase64))
	if err != nil {
		return fmt.Errorf("decode chunk body: %w", err)
	}
	now := time.Now().UTC()
	s.cleanupExpiredLocked(now)
	key := s.key(callID, requestID)
	state := s.items[key]
	if state == nil {
		return fmt.Errorf("request fragment missing start request_id=%s", requestID)
	}
	if control.ChunkTotal != state.ChunkTotal {
		return fmt.Errorf("chunk total mismatch request_id=%s want=%d got=%d", requestID, state.ChunkTotal, control.ChunkTotal)
	}
	if control.ChunkIndex > state.ChunkTotal {
		return fmt.Errorf("chunk index=%d exceeds total=%d", control.ChunkIndex, state.ChunkTotal)
	}
	if existing, ok := state.Chunks[control.ChunkIndex]; ok {
		state.Duplicates++
		if !bytes.Equal(existing, body) {
			s.deleteStateLocked(key, true)
			return fmt.Errorf("chunk conflict request_id=%s index=%d", requestID, control.ChunkIndex)
		}
		state.UpdatedAt = now
		return nil
	}
	if s.maxBytes > 0 && s.currentBytes+int64(len(body)) > s.maxBytes {
		s.rejections++
		s.deleteStateLocked(key, true)
		return fmt.Errorf("fragment store bytes quota exceeded max_fragment_bytes=%d", s.maxBytes)
	}
	state.Chunks[control.ChunkIndex] = append([]byte(nil), body...)
	state.Received += int64(len(body))
	state.StoredBytes += int64(len(body))
	state.LastChunkIndex = control.ChunkIndex
	state.UpdatedAt = now
	s.currentBytes += int64(len(body))
	return nil
}

func (s *FragmentStore) MergeParityChunk(callID string, control gb28181profile.DeviceControl) error {
	if s == nil {
		return fmt.Errorf("nil fragment store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return fmt.Errorf("missing request id")
	}
	body, err := base64.StdEncoding.DecodeString(strings.TrimSpace(control.BodyBase64))
	if err != nil {
		return fmt.Errorf("decode parity body: %w", err)
	}
	now := time.Now().UTC()
	s.cleanupExpiredLocked(now)
	key := s.key(callID, requestID)
	state := s.items[key]
	if state == nil {
		return fmt.Errorf("request fragment missing start request_id=%s", requestID)
	}
	if !state.FECEnabled {
		return nil
	}
	group := parseHeaderInt(control.Headers, fecGroupHeader)
	if group <= 0 {
		group = 1
	}
	if s.maxBytes > 0 && s.currentBytes+int64(len(body)) > s.maxBytes {
		s.rejections++
		s.deleteStateLocked(key, true)
		return fmt.Errorf("fragment store bytes quota exceeded max_fragment_bytes=%d", s.maxBytes)
	}
	if state.ParityGroups == nil {
		state.ParityGroups = map[int][][]byte{}
	}
	state.ParityGroups[group] = append(state.ParityGroups[group], append([]byte(nil), body...))
	state.StoredBytes += int64(len(body))
	state.UpdatedAt = now
	s.currentBytes += int64(len(body))
	return nil
}
func (s *FragmentStore) Finalize(callID string, control gb28181profile.DeviceControl) (gb28181profile.DeviceControl, error) {
	var assembled gb28181profile.DeviceControl
	if s == nil {
		return assembled, fmt.Errorf("nil fragment store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return assembled, fmt.Errorf("missing request id")
	}
	now := time.Now().UTC()
	s.cleanupExpiredLocked(now)
	key := s.key(callID, requestID)
	state := s.items[key]
	if state == nil {
		return assembled, fmt.Errorf("request fragment missing start request_id=%s", requestID)
	}
	state.Committed = true
	state.UpdatedAt = now
	if control.ChunkTotal > 0 && control.ChunkTotal != state.ChunkTotal {
		s.deleteStateLocked(key, false)
		return assembled, fmt.Errorf("commit chunk_total mismatch request_id=%s want=%d got=%d", requestID, state.ChunkTotal, control.ChunkTotal)
	}
	payload, err := state.assemble()
	if err != nil {
		if _, ok := err.(*FragmentMissingError); !ok {
			s.deleteStateLocked(key, false)
		}
		return assembled, err
	}
	decodedBody, err := gb28181profile.DecodeTransportBody(payload, state.PayloadEncoding)
	if err != nil {
		s.deleteStateLocked(key, false)
		return assembled, fmt.Errorf("decode assembled body: %w", err)
	}
	assembled, err = gb28181profile.ParseDeviceControl(decodedBody)
	if err != nil {
		s.deleteStateLocked(key, false)
		return assembled, fmt.Errorf("parse assembled control: %w", err)
	}
	s.deleteStateLocked(key, false)
	return assembled, nil
}
func (s *FragmentStore) Abort(callID, requestID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteStateLocked(s.key(callID, requestID), true)
}
func (s *FragmentStore) CleanupCall(callID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := strings.TrimSpace(callID) + "/"
	for key := range s.items {
		if strings.HasPrefix(key, prefix) {
			s.deleteStateLocked(key, true)
		}
	}
}
func (s *FragmentStore) key(callID, requestID string) string {
	return strings.TrimSpace(callID) + "/" + strings.TrimSpace(requestID)
}
func (s *FragmentStore) cleanupExpiredLocked(now time.Time) {
	for key, item := range s.items {
		if item == nil || now.Sub(item.UpdatedAt) > s.ttl {
			s.deleteStateLocked(key, true)
		}
	}
}
func (s *FragmentStore) deleteStateLocked(key string, eviction bool) {
	state, ok := s.items[key]
	if !ok {
		return
	}
	if state != nil {
		s.currentBytes -= state.StoredBytes
		if s.currentBytes < 0 {
			s.currentBytes = 0
		}
	}
	delete(s.items, key)
	if eviction {
		s.evictions++
	}
}
func (s *RequestFragmentState) matches(control gb28181profile.DeviceControl) bool {
	return s != nil && s.PayloadLength == control.BodyLength && s.ChunkTotal == control.ChunkTotal && s.PayloadSHA256 == strings.TrimSpace(control.BodySHA256) && s.PayloadEncoding == strings.ToLower(strings.TrimSpace(control.BodyEncoding))
}
func (s *RequestFragmentState) assemble() ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("nil request fragment state")
	}
	if s.FECEnabled {
		s.recoverMissingWithFEC()
	}
	missing := s.missingChunks()
	if len(missing) > 0 {
		return nil, &FragmentMissingError{RequestID: s.RequestID, Missing: missing}
	}
	var payload []byte
	for idx := 1; idx <= s.ChunkTotal; idx++ {
		payload = append(payload, s.Chunks[idx]...)
	}
	return payload, nil
}

func (s *RequestFragmentState) recoverMissingWithFEC() int {
	if s == nil || !s.FECEnabled || s.FECDataShards <= 0 || len(s.ParityGroups) == 0 {
		return 0
	}
	recovered := 0
	for group, parities := range s.ParityGroups {
		if len(parities) == 0 {
			continue
		}
		start := (group-1)*s.FECDataShards + 1
		end := start + s.FECDataShards - 1
		if end > s.ChunkTotal {
			end = s.ChunkTotal
		}
		missingIdx := 0
		present := make([][]byte, 0, end-start+1)
		maxLen := 0
		for idx := start; idx <= end; idx++ {
			chunk, ok := s.Chunks[idx]
			if !ok {
				if missingIdx != 0 {
					missingIdx = -1
					break
				}
				missingIdx = idx
				continue
			}
			present = append(present, chunk)
			if len(chunk) > maxLen {
				maxLen = len(chunk)
			}
		}
		if missingIdx <= 0 {
			continue
		}
		parity := parities[0]
		if len(parity) > maxLen {
			maxLen = len(parity)
		}
		recoveredChunk := make([]byte, maxLen)
		copy(recoveredChunk, parity)
		for _, chunk := range present {
			for i := 0; i < maxLen; i++ {
				var b byte
				if i < len(chunk) {
					b = chunk[i]
				}
				recoveredChunk[i] ^= b
			}
		}
		// trim zero padding. If the missing shard is the tail shard, fit the original payload length.
		required := maxLen
		knownBytes := int64(0)
		for idx, chunk := range s.Chunks {
			if idx == missingIdx {
				continue
			}
			knownBytes += int64(len(chunk))
		}
		if remaining := int(s.PayloadLength - knownBytes); remaining > 0 && remaining < required {
			required = remaining
		}
		recoveredChunk = append([]byte(nil), recoveredChunk[:required]...)
		s.Chunks[missingIdx] = recoveredChunk
		s.StoredBytes += int64(len(recoveredChunk))
		recovered++
	}
	return recovered
}

func (s *FragmentStore) SnapshotStates() map[string]RequestFragmentState {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]RequestFragmentState, len(s.items))
	for key, item := range s.items {
		if item == nil {
			continue
		}
		clone := *item
		if item.Chunks != nil {
			clone.Chunks = map[int][]byte{}
			for idx, chunk := range item.Chunks {
				clone.Chunks[idx] = append([]byte(nil), chunk...)
			}
		}
		if item.ParityGroups != nil {
			clone.ParityGroups = map[int][][]byte{}
			for group, shards := range item.ParityGroups {
				dup := make([][]byte, 0, len(shards))
				for _, shard := range shards {
					dup = append(dup, append([]byte(nil), shard...))
				}
				clone.ParityGroups[group] = dup
			}
		}
		out[key] = clone
	}
	return out
}

func (s *FragmentStore) RestoreStates(items map[string]RequestFragmentState) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = map[string]*RequestFragmentState{}
	s.currentBytes = 0
	for key, item := range items {
		clone := item
		if clone.Chunks == nil {
			clone.Chunks = map[int][]byte{}
		}
		if clone.ParityGroups == nil && clone.FECEnabled {
			clone.ParityGroups = map[int][][]byte{}
		}
		st := &clone
		s.items[key] = st
		s.currentBytes += st.StoredBytes
	}
}
func (s *RequestFragmentState) missingChunks() []int {
	if s == nil || s.ChunkTotal <= 0 {
		return nil
	}
	missing := make([]int, 0)
	for idx := 1; idx <= s.ChunkTotal; idx++ {
		if _, ok := s.Chunks[idx]; !ok {
			missing = append(missing, idx)
		}
	}
	return missing
}
