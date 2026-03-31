package proxy

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

type TransferCategory string

const (
	TransferCategoryDownload TransferCategory = "download"
	TransferCategoryPlayback TransferCategory = "playback"
)

type TransferStatus string

const (
	TransferStatusActive    TransferStatus = "active"
	TransferStatusCompleted TransferStatus = "completed"
	TransferStatusAborted   TransferStatus = "aborted"
)

type TransferSession struct {
	ID                 string                 `json:"id"`
	MappingID          string                 `json:"mapping_id,omitempty"`
	DeviceID           string                 `json:"device_id,omitempty"`
	Category           TransferCategory       `json:"category"`
	Method             string                 `json:"method,omitempty"`
	RangeStart         int64                  `json:"range_start"`
	RangeEnd           int64                  `json:"range_end"`
	TotalLength        int64                  `json:"total_length"`
	ChunkSizeBytes     int64                  `json:"chunk_size_bytes"`
	WindowBytes        int64                  `json:"window_bytes"`
	DeviceWindowBytes  int64                  `json:"device_window_bytes"`
	BytesSent          int64                  `json:"bytes_sent"`
	AckOffset          int64                  `json:"ack_offset"`
	BacklogBytes       int64                  `json:"backlog_bytes"`
	ChunksFetched      int                    `json:"chunks_fetched"`
	FirstByteLatencyMS int64                  `json:"first_byte_latency_ms"`
	LastChunkLatencyMS int64                  `json:"last_chunk_latency_ms"`
	Status             TransferStatus         `json:"status"`
	DeliveryMode       string                 `json:"delivery_mode,omitempty"`
	LifecycleState     TransferLifecycleState `json:"lifecycle_state,omitempty"`
	FailedStage        string                 `json:"failed_stage,omitempty"`
	FirstDataReadyAt   time.Time              `json:"first_data_ready_at,omitempty"`
	BodyCopyFinishedAt time.Time              `json:"body_copy_finished_at,omitempty"`
	LastProgressAt     time.Time              `json:"last_progress_at,omitempty"`
	FallbackCount      int                    `json:"fallback_count,omitempty"`
	StartedAt          time.Time              `json:"started_at"`
	CompletedAt        time.Time              `json:"completed_at,omitempty"`
	LastActivityAt     time.Time              `json:"last_activity_at,omitempty"`
	LastError          string                 `json:"last_error,omitempty"`
	AbortReason        string                 `json:"abort_reason,omitempty"`
}

type UploadTransferSession struct {
	ID              string    `json:"id"`
	MappingID       string    `json:"mapping_id,omitempty"`
	Method          string    `json:"method,omitempty"`
	Path            string    `json:"path,omitempty"`
	BytesReceived   int64     `json:"bytes_received"`
	AckOffset       int64     `json:"ack_offset"`
	TotalLength     int64     `json:"total_length"`
	WindowBytes     int64     `json:"window_bytes"`
	ContentType     string    `json:"content_type,omitempty"`
	ResumeSupported bool      `json:"resume_supported"`
	CreatedAt       time.Time `json:"created_at"`
	LastAccessAt    time.Time `json:"last_access_at"`
}

type TransferSnapshot struct {
	RangeFetchChunkBytes         int64                   `json:"range_fetch_chunk_bytes"`
	TransferSessionIdleTimeoutMS int64                   `json:"transfer_session_idle_timeout_ms"`
	ActiveCount                  int                     `json:"active_count"`
	ActiveDownloadCount          int                     `json:"active_download_count"`
	ActivePlaybackCount          int                     `json:"active_playback_count"`
	StartedTotal                 uint64                  `json:"started_total"`
	CompletedTotal               uint64                  `json:"completed_total"`
	AbortedTotal                 uint64                  `json:"aborted_total"`
	TransferAbortTotal           uint64                  `json:"transfer_abort_total"`
	ActiveBytesInFlight          int64                   `json:"active_bytes_in_flight"`
	TransferBytesInFlight        int64                   `json:"transfer_bytes_in_flight"`
	TransferBacklogBytes         int64                   `json:"transfer_backlog_bytes"`
	CompletedBytesTotal          int64                   `json:"completed_bytes_total"`
	AbortedBytesTotal            int64                   `json:"aborted_bytes_total"`
	FirstByteLatencyMS           int64                   `json:"first_byte_latency_ms"`
	SeekLatencyMS                int64                   `json:"seek_latency_ms"`
	Range206Total                uint64                  `json:"range_206_total"`
	RangeSeekTotal               uint64                  `json:"range_seek_total"`
	PlaybackStallTotal           uint64                  `json:"playback_stall_total"`
	AbortReasons                 map[string]uint64       `json:"abort_reasons,omitempty"`
	ActiveSessions               []TransferSession       `json:"active_sessions,omitempty"`
	ActiveUploadCount            int                     `json:"active_upload_count"`
	ActiveUploadBytesReceived    int64                   `json:"active_upload_bytes_received"`
	ActiveUploadSessions         []UploadTransferSession `json:"active_upload_sessions,omitempty"`
}

type activeTransferSession struct {
	session TransferSession
	cancel  context.CancelFunc
}

type transferRuntime struct {
	mu                    sync.Mutex
	sessions              map[string]*activeTransferSession
	startedTotal          uint64
	completedTotal        uint64
	abortedTotal          uint64
	completedBytes        int64
	abortedBytes          int64
	firstByteLatencyTotal int64
	firstByteLatencyCount uint64
	seekLatencyTotal      int64
	seekLatencyCount      uint64
	range206Total         uint64
	rangeSeekTotal        uint64
	playbackStallTotal    uint64
	abortReasons          map[string]uint64
}

func newTransferRuntime() *transferRuntime {
	return &transferRuntime{sessions: map[string]*activeTransferSession{}, abortReasons: map[string]uint64{}}
}

func (r *transferRuntime) begin(session TransferSession, cancel context.CancelFunc) string {
	if r == nil {
		return session.ID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if session.ID == "" {
		session.ID = time.Now().UTC().Format("20060102T150405.000000000")
	}
	now := time.Now().UTC()
	if session.StartedAt.IsZero() {
		session.StartedAt = now
	}
	session.LastActivityAt = now
	session.LastProgressAt = now
	session.Status = TransferStatusActive
	if session.LifecycleState == "" {
		session.LifecycleState = TransferLifecycleInit
	}
	copy := session
	r.sessions[session.ID] = &activeTransferSession{session: copy, cancel: cancel}
	r.startedTotal++
	return session.ID
}

func (r *transferRuntime) observeRange(id string, partial bool, seek bool) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.sessions[id]
	if item == nil {
		return
	}
	if partial {
		r.range206Total++
	}
	if seek {
		r.rangeSeekTotal++
	}
	item.session.LastActivityAt = time.Now().UTC()
}

func (r *transferRuntime) updateWindows(id string, perTransfer, perDevice int64) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if item := r.sessions[id]; item != nil {
		item.session.WindowBytes = perTransfer
		item.session.DeviceWindowBytes = perDevice
		item.session.LastActivityAt = time.Now().UTC()
	}
}

func (r *transferRuntime) reserveBacklog(id string, n int64) {
	if r == nil || id == "" || n <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if item := r.sessions[id]; item != nil {
		item.session.BacklogBytes += n
		item.session.LastActivityAt = time.Now().UTC()
	}
}

func (r *transferRuntime) releaseBacklog(id string, n int64) {
	if r == nil || id == "" || n <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if item := r.sessions[id]; item != nil {
		item.session.BacklogBytes -= n
		if item.session.BacklogBytes < 0 {
			item.session.BacklogBytes = 0
		}
		item.session.LastActivityAt = time.Now().UTC()
	}
}

func (r *transferRuntime) observeBytes(id string, n int64) {
	if r == nil || id == "" || n <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if item := r.sessions[id]; item != nil {
		item.session.BytesSent += n
		item.session.AckOffset += n
		item.session.LastActivityAt = time.Now().UTC()
	}
}

func (r *transferRuntime) observeChunk(id string, latency time.Duration) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.sessions[id]
	if item == nil {
		return
	}
	item.session.ChunksFetched++
	if latency > 0 {
		item.session.LastChunkLatencyMS = latency.Milliseconds()
		if item.session.Category == TransferCategoryPlayback && latency >= time.Second {
			r.playbackStallTotal++
		}
	}
	item.session.LastActivityAt = time.Now().UTC()
}

func (r *transferRuntime) observeFirstByte(id string) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.sessions[id]
	if item == nil || item.session.FirstByteLatencyMS > 0 {
		return
	}
	latency := time.Since(item.session.StartedAt)
	if latency < 0 {
		latency = 0
	}
	ms := latency.Milliseconds()
	item.session.FirstByteLatencyMS = ms
	item.session.LastActivityAt = time.Now().UTC()
	r.firstByteLatencyTotal += ms
	r.firstByteLatencyCount++
	if item.session.RangeStart > 0 {
		r.seekLatencyTotal += ms
		r.seekLatencyCount++
	}
}

func (r *transferRuntime) abort(id string, reason string) {
	if r == nil || id == "" {
		return
	}
	var cancel context.CancelFunc
	r.mu.Lock()
	if item := r.sessions[id]; item != nil {
		item.session.AbortReason = strings.TrimSpace(reason)
		item.session.LastError = strings.TrimSpace(reason)
		cancel = item.cancel
	}
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (r *transferRuntime) finish(id string, err error) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.sessions[id]
	if item == nil {
		return
	}
	item.session.CompletedAt = time.Now().UTC()
	item.session.LastActivityAt = item.session.CompletedAt
	if err != nil {
		item.session.Status = TransferStatusAborted
		item.session.LastError = err.Error()
		if strings.TrimSpace(item.session.AbortReason) == "" {
			item.session.AbortReason = classifyTransferAbortReason(err)
		}
		r.abortedTotal++
		r.abortedBytes += item.session.BytesSent
		r.abortReasons[item.session.AbortReason]++
	} else {
		item.session.Status = TransferStatusCompleted
		r.completedTotal++
		r.completedBytes += item.session.BytesSent
	}
	delete(r.sessions, id)
}

func (r *transferRuntime) snapshot() TransferSnapshot {
	if r == nil {
		return TransferSnapshot{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := TransferSnapshot{
		StartedTotal:        r.startedTotal,
		CompletedTotal:      r.completedTotal,
		AbortedTotal:        r.abortedTotal,
		TransferAbortTotal:  r.abortedTotal,
		CompletedBytesTotal: r.completedBytes,
		AbortedBytesTotal:   r.abortedBytes,
		Range206Total:       r.range206Total,
		RangeSeekTotal:      r.rangeSeekTotal,
		PlaybackStallTotal:  r.playbackStallTotal,
		AbortReasons:        map[string]uint64{},
		ActiveSessions:      make([]TransferSession, 0, len(r.sessions)),
	}
	if r.firstByteLatencyCount > 0 {
		out.FirstByteLatencyMS = r.firstByteLatencyTotal / int64(r.firstByteLatencyCount)
	}
	if r.seekLatencyCount > 0 {
		out.SeekLatencyMS = r.seekLatencyTotal / int64(r.seekLatencyCount)
	}
	for k, v := range r.abortReasons {
		out.AbortReasons[k] = v
	}
	for _, item := range r.sessions {
		if item == nil {
			continue
		}
		copy := item.session
		out.ActiveCount++
		out.ActiveBytesInFlight += copy.BytesSent
		out.TransferBytesInFlight += copy.BytesSent
		out.TransferBacklogBytes += copy.BacklogBytes
		switch copy.Category {
		case TransferCategoryPlayback:
			out.ActivePlaybackCount++
		default:
			out.ActiveDownloadCount++
		}
		out.ActiveSessions = append(out.ActiveSessions, copy)
	}
	sort.Slice(out.ActiveSessions, func(i, j int) bool { return out.ActiveSessions[i].ID < out.ActiveSessions[j].ID })
	return out
}

func classifyTransferAbortReason(err error) string {
	if err == nil {
		return ""
	}
	switch err {
	case context.Canceled:
		return "client_cancel"
	case context.DeadlineExceeded:
		return "timeout_abort"
	}
	message := strings.ToLower(strings.TrimSpace(err.Error()))
	switch {
	case strings.Contains(message, "context canceled"):
		return "client_cancel"
	case strings.Contains(message, "deadline exceeded"):
		return "timeout_abort"
	case strings.Contains(message, "closed pipe") || strings.Contains(message, "broken pipe"):
		return "downstream_disconnect"
	default:
		return "transfer_abort"
	}
}
