package proxy

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type inboundUploadTransferSession struct {
	ID              string
	Prepared        *PreparedRequest
	BodyPath        string
	BytesReceived   int64
	TotalLength     int64
	AckOffset       int64
	WindowBytes     int64
	ContentType     string
	CreatedAt       time.Time
	LastAccessAt    time.Time
	ResumeSupported bool
}

type inboundUploadTransferRuntime struct {
	mu                 sync.Mutex
	sessions           map[string]*inboundUploadTransferSession
	defaultWindowBytes int64
}

func newInboundUploadTransferRuntime(windowBytes ...int64) *inboundUploadTransferRuntime {
	defaultWindowBytes := normalizedRangeFetchChunkSize(DefaultOptions().RangeFetchChunkBytes)
	if len(windowBytes) > 0 {
		defaultWindowBytes = normalizedRangeFetchChunkSize(windowBytes[0])
	}
	return &inboundUploadTransferRuntime{sessions: map[string]*inboundUploadTransferSession{}, defaultWindowBytes: defaultWindowBytes}
}

func (r *inboundUploadTransferRuntime) setDefaultWindowBytes(windowBytes int64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defaultWindowBytes = normalizedRangeFetchChunkSize(windowBytes)
}

func (r *inboundUploadTransferRuntime) put(session *inboundUploadTransferSession) string {
	if r == nil || session == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.TrimSpace(session.ID) == "" {
		session.ID = time.Now().UTC().Format("20060102T150405.000000000")
	}
	now := time.Now().UTC()
	if session.CreatedAt.IsZero() {
		session.CreatedAt = now
	}
	if session.WindowBytes <= 0 {
		session.WindowBytes = r.defaultWindowBytes
	}
	session.LastAccessAt = now
	r.sessions[session.ID] = session
	return session.ID
}

func (r *inboundUploadTransferRuntime) get(id string) (*inboundUploadTransferSession, bool) {
	if r == nil || strings.TrimSpace(id) == "" {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.sessions[strings.TrimSpace(id)]
	if !ok || item == nil {
		return nil, false
	}
	item.LastAccessAt = time.Now().UTC()
	clone := *item
	if item.Prepared != nil {
		clone.Prepared = item.Prepared.CloneShallow()
	}
	return &clone, true
}

func (r *inboundUploadTransferRuntime) update(session *inboundUploadTransferSession) {
	if r == nil || session == nil || strings.TrimSpace(session.ID) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	session.LastAccessAt = time.Now().UTC()
	r.sessions[strings.TrimSpace(session.ID)] = session
}

func (r *inboundUploadTransferRuntime) delete(id string) {
	if r == nil || strings.TrimSpace(id) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, strings.TrimSpace(id))
}
func (r *inboundUploadTransferRuntime) cleanup(session *inboundUploadTransferSession) {
	if session == nil {
		return
	}
	if strings.TrimSpace(session.BodyPath) != "" {
		_ = os.Remove(session.BodyPath)
	}
	r.delete(session.ID)
}

func newInboundUploadSession(mapping Mapping, control gb28181profile.DeviceControl, defaultWindowBytes int64) (*inboundUploadTransferSession, error) {
	path, err := createUploadBodyTempFile()
	if err != nil {
		return nil, err
	}
	prepared, err := prepareInboundSkeleton(mapping, control)
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	prepared.Body = nil
	prepared.BodyTempFile = path
	prepared.BodyContentLength = 0
	totalLength := parseContentLength(requestMetadataValue(control, transferTotalLengthHeader))
	return &inboundUploadTransferSession{Prepared: prepared, BodyPath: path, TotalLength: totalLength, WindowBytes: normalizedRangeFetchChunkSize(defaultWindowBytes), ContentType: strings.TrimSpace(control.BodyContentType), ResumeSupported: true}, nil
}

func createUploadBodyTempFile() (string, error) {
	file, err := os.CreateTemp("", "httpoversip-transfer-upload-*.bin")
	if err != nil {
		return "", fmt.Errorf("create upload transfer file: %w", err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close upload transfer file: %w", err)
	}
	return path, nil
}

func appendUploadChunk(session *inboundUploadTransferSession, offset int64, payload []byte) error {
	if session == nil {
		return fmt.Errorf("nil upload transfer session")
	}
	if offset != session.BytesReceived {
		return fmt.Errorf("unexpected upload offset=%d ack=%d", offset, session.BytesReceived)
	}
	file, err := os.OpenFile(session.BodyPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open upload transfer file: %w", err)
	}
	defer file.Close()
	written, err := file.Write(payload)
	if err != nil {
		return fmt.Errorf("append upload transfer chunk: %w", err)
	}
	session.BytesReceived += int64(written)
	session.AckOffset = session.BytesReceived
	return nil
}

func (r *inboundUploadTransferRuntime) pruneExpired(now time.Time, maxIdle time.Duration) int {
	if r == nil || maxIdle <= 0 {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	removed := 0
	for id, item := range r.sessions {
		if item == nil || now.Sub(item.LastAccessAt) > maxIdle {
			if item != nil && strings.TrimSpace(item.BodyPath) != "" {
				_ = os.Remove(item.BodyPath)
			}
			delete(r.sessions, id)
			removed++
		}
	}
	return removed
}

func buildTransferProgressResponse(statusCode int, payload string, sessionID string, direction string, ackOffset int64, resumeOffset int64, windowBytes int64, totalLength int64, extra http.Header) *http.Response {
	body := []byte(payload)
	headers := make(http.Header)
	headers.Set(transferProtocolVersionHeader, "v1")
	headers.Set(transferSessionIDHeader, strings.TrimSpace(sessionID))
	headers.Set(transferDirectionHeader, strings.TrimSpace(direction))
	headers.Set(transferAckOffsetHeader, strconv.FormatInt(ackOffset, 10))
	headers.Set(transferResumeOffsetHeader, strconv.FormatInt(resumeOffset, 10))
	headers.Set(transferWindowBytesHeader, strconv.FormatInt(windowBytes, 10))
	if totalLength > 0 {
		headers.Set(transferTotalLengthHeader, strconv.FormatInt(totalLength, 10))
	}
	if extra != nil {
		copyResponseHeaders(headers, extra)
	}
	headers.Set("Content-Type", "application/json")
	headers.Set("Content-Length", strconv.Itoa(len(body)))
	return &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)), Header: headers, Body: io.NopCloser(strings.NewReader(payload)), ContentLength: int64(len(body))}
}

func (r *inboundUploadTransferRuntime) snapshot() []UploadTransferSession {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]UploadTransferSession, 0, len(r.sessions))
	for _, item := range r.sessions {
		if item == nil {
			continue
		}
		path := ""
		method := ""
		mappingID := ""
		if item.Prepared != nil {
			path = item.Prepared.TargetPath()
			method = item.Prepared.Method
			mappingID = item.Prepared.MappingID
		}
		out = append(out, UploadTransferSession{
			ID:              item.ID,
			MappingID:       mappingID,
			Method:          method,
			Path:            path,
			BytesReceived:   item.BytesReceived,
			AckOffset:       item.AckOffset,
			TotalLength:     item.TotalLength,
			WindowBytes:     item.WindowBytes,
			ContentType:     item.ContentType,
			ResumeSupported: item.ResumeSupported,
			CreatedAt:       item.CreatedAt,
			LastAccessAt:    item.LastAccessAt,
		})
	}
	return out
}
