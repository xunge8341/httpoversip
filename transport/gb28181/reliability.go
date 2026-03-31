package gb28181

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

const (
	repairMissingChunksHeader = "Repair-Missing-Chunks"
	repairOriginalStageHeader = "Repair-Original-Stage"
	repairRequestedAtHeader   = "Repair-Requested-At"
	repairAttemptHeader       = "Repair-Attempt"
	repairFailureClassHeader  = "Repair-Failure-Class"
	fecEnabledHeader          = "FEC-Enabled"
	fecDataShardsHeader       = "FEC-Data-Shards"
	fecParityShardsHeader     = "FEC-Parity-Shards"
	fecProtectedChunksHeader  = "FEC-Protected-Chunks"
	fecModeHeader             = "FEC-Mode"
	fecRoleHeader             = "FEC-Role"
	fecGroupHeader            = "FEC-Group"
	fecReplicaHeader          = "FEC-Replica"
)

type ReliabilitySnapshot struct {
	FragmentStartTotal          uint64    `json:"fragment_start_total"`
	FragmentChunkTotal          uint64    `json:"fragment_chunk_total"`
	FragmentCommitTotal         uint64    `json:"fragment_commit_total"`
	FragmentGapDetectedTotal    uint64    `json:"fragment_gap_detected_total"`
	MissingChunkTotal           uint64    `json:"missing_chunk_total"`
	RequestRepairHintSentTotal  uint64    `json:"request_repair_hint_sent_total"`
	ResponseRepairHintSentTotal uint64    `json:"response_repair_hint_sent_total"`
	RepairHintReceivedTotal     uint64    `json:"repair_hint_received_total"`
	RepairResendTotal           uint64    `json:"repair_resend_total"`
	RepairReplaySuppressedTotal uint64    `json:"repair_replay_suppressed_total"`
	RepairRoundLimitTotal       uint64    `json:"repair_round_limit_total"`
	RepairFailureMissingTotal   uint64    `json:"repair_failure_missing_total"`
	RepairFailureQuotaTotal     uint64    `json:"repair_failure_quota_total"`
	RepairFailureConflictTotal  uint64    `json:"repair_failure_conflict_total"`
	RepairFailureDecodeTotal    uint64    `json:"repair_failure_decode_total"`
	ReversePullRejectedTotal    uint64    `json:"reverse_pull_rejected_total"`
	FECProtectedPlanTotal       uint64    `json:"fec_protected_plan_total"`
	FECProtectedChunksTotal     uint64    `json:"fec_protected_chunks_total"`
	FECParityChunkTotal         uint64    `json:"fec_parity_chunk_total"`
	FECRecoveredChunkTotal      uint64    `json:"fec_recovered_chunk_total"`
	LastUpdatedAt               time.Time `json:"last_updated_at,omitempty"`
}

type reliabilityRuntime struct {
	mu       sync.Mutex
	snapshot ReliabilitySnapshot
}

func newReliabilityRuntime() *reliabilityRuntime { return &reliabilityRuntime{} }

func (r *reliabilityRuntime) observeStage(stage string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := strings.TrimSpace(stage)
	switch s {
	case TunnelStageRequestFragmentStart, TunnelStageResponseStart:
		r.snapshot.FragmentStartTotal++
	case TunnelStageRequestFragmentChunk, TunnelStageResponseChunk:
		r.snapshot.FragmentChunkTotal++
	case TunnelStageRequestFragmentCommit, TunnelStageResponseEnd:
		r.snapshot.FragmentCommitTotal++
	}
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeGap(missing []int) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.FragmentGapDetectedTotal++
	r.snapshot.MissingChunkTotal += uint64(len(missing))
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeRepairHintSent(stage string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch strings.TrimSpace(stage) {
	case TunnelStageRequestRepairHint:
		r.snapshot.RequestRepairHintSentTotal++
	case TunnelStageResponseRepairHint:
		r.snapshot.ResponseRepairHintSentTotal++
	}
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeRepairHintReceived() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.RepairHintReceivedTotal++
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeRepairResend(chunks int) {
	if r == nil {
		return
	}
	if chunks < 0 {
		chunks = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.RepairResendTotal += uint64(chunks)
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeRepairReplaySuppressed(chunks int) {
	if r == nil {
		return
	}
	if chunks < 0 {
		chunks = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.RepairReplaySuppressedTotal += uint64(chunks)
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeRepairRoundLimit() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.RepairRoundLimitTotal++
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeRepairFailure(class string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch strings.TrimSpace(class) {
	case "missing_chunks":
		r.snapshot.RepairFailureMissingTotal++
	case "quota_exceeded":
		r.snapshot.RepairFailureQuotaTotal++
	case "chunk_conflict":
		r.snapshot.RepairFailureConflictTotal++
	default:
		r.snapshot.RepairFailureDecodeTotal++
	}
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeReversePullRejected() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.ReversePullRejectedTotal++
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeFECProtectedPlan(chunks int) {
	if r == nil {
		return
	}
	if chunks < 0 {
		chunks = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.FECProtectedPlanTotal++
	r.snapshot.FECProtectedChunksTotal += uint64(chunks)
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeFECParityChunks(chunks int) {
	if r == nil {
		return
	}
	if chunks < 0 {
		chunks = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.FECParityChunkTotal += uint64(chunks)
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) observeFECRecoveredChunks(chunks int) {
	if r == nil {
		return
	}
	if chunks < 0 {
		chunks = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.FECRecoveredChunkTotal += uint64(chunks)
	r.snapshot.LastUpdatedAt = time.Now().UTC()
}

func (r *reliabilityRuntime) Snapshot() ReliabilitySnapshot {
	if r == nil {
		return ReliabilitySnapshot{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot
}

type FragmentGapReport struct {
	RequestID      string    `json:"request_id"`
	CallID         string    `json:"call_id"`
	Stage          string    `json:"stage"`
	ChunkTotal     int       `json:"chunk_total"`
	ReceivedChunks int       `json:"received_chunks"`
	MissingChunks  []int     `json:"missing_chunks,omitempty"`
	UpdatedAt      time.Time `json:"updated_at,omitempty"`
}

func classifyRepairFailure(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	switch {
	case strings.Contains(msg, "missing"):
		return "missing_chunks"
	case strings.Contains(msg, "quota"):
		return "quota_exceeded"
	case strings.Contains(msg, "conflict"):
		return "chunk_conflict"
	default:
		return "decode_failed"
	}
}

func isFECParityControl(control gb28181profile.DeviceControl) bool {
	for _, item := range control.Headers {
		if strings.EqualFold(strings.TrimSpace(item.Key), fecRoleHeader) && strings.EqualFold(strings.TrimSpace(item.Value), "parity") {
			return true
		}
	}
	return false
}

func appendOrReplaceHeaderKV(headers []gb28181profile.HeaderKV, key string, value any) []gb28181profile.HeaderKV {
	return appendOrReplaceHeader(headers, key, fmt.Sprintf("%v", value))
}

func getHeaderValue(headers []gb28181profile.HeaderKV, key string) string {
	for _, item := range headers {
		if strings.EqualFold(strings.TrimSpace(item.Key), key) {
			return strings.TrimSpace(item.Value)
		}
	}
	return ""
}

func parseHeaderInt(headers []gb28181profile.HeaderKV, key string) int {
	v, _ := strconv.Atoi(getHeaderValue(headers, key))
	return v
}

func applyFECHeaders(plan *FragmentPlan, dataShards, parityShards int) {
	if plan == nil {
		return
	}
	if dataShards <= 0 {
		dataShards = 1
	}
	if parityShards <= 0 {
		parityShards = 1
	}
	for _, control := range []*gb28181profile.DeviceControl{&plan.Start, &plan.Commit} {
		control.Headers = appendOrReplaceHeaderKV(control.Headers, fecEnabledHeader, true)
		control.Headers = appendOrReplaceHeaderKV(control.Headers, fecDataShardsHeader, dataShards)
		control.Headers = appendOrReplaceHeaderKV(control.Headers, fecParityShardsHeader, parityShards)
		control.Headers = appendOrReplaceHeaderKV(control.Headers, fecProtectedChunksHeader, len(plan.Chunks))
		control.Headers = appendOrReplaceHeaderKV(control.Headers, fecModeHeader, "xor-stripe")
	}
	for i := range plan.Chunks {
		group := (i / dataShards) + 1
		plan.Chunks[i].Headers = appendOrReplaceHeaderKV(plan.Chunks[i].Headers, fecEnabledHeader, true)
		plan.Chunks[i].Headers = appendOrReplaceHeaderKV(plan.Chunks[i].Headers, fecDataShardsHeader, dataShards)
		plan.Chunks[i].Headers = appendOrReplaceHeaderKV(plan.Chunks[i].Headers, fecParityShardsHeader, parityShards)
		plan.Chunks[i].Headers = appendOrReplaceHeaderKV(plan.Chunks[i].Headers, fecProtectedChunksHeader, len(plan.Chunks))
		plan.Chunks[i].Headers = appendOrReplaceHeaderKV(plan.Chunks[i].Headers, fecModeHeader, "xor-stripe")
		plan.Chunks[i].Headers = appendOrReplaceHeaderKV(plan.Chunks[i].Headers, fecRoleHeader, "data")
		plan.Chunks[i].Headers = appendOrReplaceHeaderKV(plan.Chunks[i].Headers, fecGroupHeader, group)
	}
	parityControls, parityPayloads := buildFECParityControls(plan, dataShards, parityShards)
	if len(parityControls) > 0 {
		plan.Chunks = append(plan.Chunks, parityControls...)
		plan.ChunkPayloads = append(plan.ChunkPayloads, parityPayloads...)
	}
}

func buildRepairHintControl(base gb28181profile.DeviceControl, stage string, missing []int) gb28181profile.DeviceControl {
	missing = normalizeChunkIndexes(missing)
	headers := cloneHeaderItems(base.Headers)
	attempt := parseHeaderInt(headers, repairAttemptHeader) + 1
	if attempt <= 0 {
		attempt = 1
	}
	headers = appendOrReplaceHeader(headers, repairMissingChunksHeader, chunkIndexesToCSV(missing))
	headers = appendOrReplaceHeader(headers, repairOriginalStageHeader, strings.TrimSpace(base.TunnelStage))
	headers = appendOrReplaceHeader(headers, repairRequestedAtHeader, time.Now().UTC().Format(time.RFC3339Nano))
	headers = appendOrReplaceHeader(headers, repairAttemptHeader, strconv.Itoa(attempt))
	headers = appendOrReplaceHeader(headers, repairFailureClassHeader, "missing_chunks")
	reason := fmt.Sprintf("missing_chunks=%s", chunkIndexesToCSV(missing))
	return gb28181profile.DeviceControl{
		CmdType:         firstNonEmptyString(strings.TrimSpace(base.CmdType), "DeviceControl"),
		TunnelStage:     stage,
		RequestID:       strings.TrimSpace(base.RequestID),
		IntentID:        strings.TrimSpace(base.IntentID),
		RelatedCode:     strings.TrimSpace(base.RelatedCode),
		DeviceID:        strings.TrimSpace(base.DeviceID),
		ResponseMode:    firstNonEmptyString(strings.TrimSpace(base.ResponseMode), "inline"),
		Reason:          reason,
		ChunkTotal:      base.ChunkTotal,
		PendingWindowMS: base.PendingWindowMS,
		Headers:         headers,
	}
}

func parseRepairHint(control gb28181profile.DeviceControl) []int {
	for _, item := range control.Headers {
		if strings.EqualFold(strings.TrimSpace(item.Key), repairMissingChunksHeader) {
			return csvToChunkIndexes(item.Value)
		}
	}
	reason := strings.TrimSpace(control.Reason)
	if idx := strings.Index(reason, "missing_chunks="); idx >= 0 {
		return csvToChunkIndexes(reason[idx+len("missing_chunks="):])
	}
	return nil
}

func isRepairHintStage(stage string) bool {
	s := strings.TrimSpace(stage)
	return s == TunnelStageRequestRepairHint || s == TunnelStageResponseRepairHint
}

func normalizeChunkIndexes(items []int) []int {
	if len(items) == 0 {
		return nil
	}
	seen := map[int]struct{}{}
	out := make([]int, 0, len(items))
	for _, item := range items {
		if item <= 0 {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	sort.Ints(out)
	return out
}

func chunkIndexesToCSV(items []int) string {
	items = normalizeChunkIndexes(items)
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, strconv.Itoa(item))
	}
	return strings.Join(parts, ",")
}

func csvToChunkIndexes(raw string) []int {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		value, err := strconv.Atoi(part)
		if err != nil || value <= 0 {
			continue
		}
		out = append(out, value)
	}
	return normalizeChunkIndexes(out)
}

func cloneHeaderItems(items []gb28181profile.HeaderKV) []gb28181profile.HeaderKV {
	if len(items) == 0 {
		return nil
	}
	out := make([]gb28181profile.HeaderKV, len(items))
	copy(out, items)
	return out
}

func appendOrReplaceHeader(items []gb28181profile.HeaderKV, key, value string) []gb28181profile.HeaderKV {
	trimmedKey := strings.TrimSpace(key)
	for idx := range items {
		if strings.EqualFold(strings.TrimSpace(items[idx].Key), trimmedKey) {
			items[idx].Key = trimmedKey
			items[idx].Value = value
			return items
		}
	}
	return append(items, gb28181profile.HeaderKV{Key: trimmedKey, Value: value})
}

func appendHeaders(headers []gb28181profile.HeaderKV, values ...gb28181profile.HeaderKV) []gb28181profile.HeaderKV {
	out := cloneHeaderItems(headers)
	for _, item := range values {
		out = appendOrReplaceHeader(out, item.Key, item.Value)
	}
	return out
}

func buildFECParityControls(plan *FragmentPlan, dataShards, parityShards int) ([]gb28181profile.DeviceControl, [][]byte) {
	if plan == nil || len(plan.ChunkPayloads) == 0 || dataShards <= 0 || parityShards <= 0 {
		return nil, nil
	}
	controls := make([]gb28181profile.DeviceControl, 0)
	payloads := make([][]byte, 0)
	for start := 0; start < len(plan.ChunkPayloads); start += dataShards {
		end := start + dataShards
		if end > len(plan.ChunkPayloads) {
			end = len(plan.ChunkPayloads)
		}
		group := (start / dataShards) + 1
		parity := xorParity(plan.ChunkPayloads[start:end])
		for replica := 1; replica <= parityShards; replica++ {
			item := plan.Control
			item.TunnelStage = plan.Chunks[0].TunnelStage
			item.BodyBase64 = base64.StdEncoding.EncodeToString(parity)
			item.ChunkIndex = 0
			item.ChunkTotal = len(plan.ChunkPayloads)
			item.Headers = appendHeaders(item.Headers,
				gb28181profile.HeaderKV{Key: fecEnabledHeader, Value: "true"},
				gb28181profile.HeaderKV{Key: fecDataShardsHeader, Value: strconv.Itoa(dataShards)},
				gb28181profile.HeaderKV{Key: fecParityShardsHeader, Value: strconv.Itoa(parityShards)},
				gb28181profile.HeaderKV{Key: fecProtectedChunksHeader, Value: strconv.Itoa(len(plan.ChunkPayloads))},
				gb28181profile.HeaderKV{Key: fecModeHeader, Value: "xor-stripe"},
				gb28181profile.HeaderKV{Key: fecRoleHeader, Value: "parity"},
				gb28181profile.HeaderKV{Key: fecGroupHeader, Value: strconv.Itoa(group)},
				gb28181profile.HeaderKV{Key: fecReplicaHeader, Value: strconv.Itoa(replica)},
			)
			controls = append(controls, item)
			payloads = append(payloads, append([]byte(nil), parity...))
		}
	}
	return controls, payloads
}

func xorParity(items [][]byte) []byte {
	maxLen := 0
	for _, item := range items {
		if len(item) > maxLen {
			maxLen = len(item)
		}
	}
	if maxLen == 0 {
		return nil
	}
	out := make([]byte, maxLen)
	for _, item := range items {
		for idx := 0; idx < maxLen; idx++ {
			var b byte
			if idx < len(item) {
				b = item[idx]
			}
			out[idx] ^= b
		}
	}
	return out
}
