package proxy

import (
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type originTransferSession struct {
	ID              string
	Prepared        *PreparedRequest
	TotalLength     int64
	ContentType     string
	ETag            string
	LastModified    string
	AcceptRanges    bool
	CreatedAt       time.Time
	LastAccessAt    time.Time
	DataPlaneCancel context.CancelFunc
}

type originTransferRuntime struct {
	mu       sync.Mutex
	sessions map[string]*originTransferSession
}

func newOriginTransferRuntime() *originTransferRuntime {
	return &originTransferRuntime{sessions: map[string]*originTransferSession{}}
}

func fallbackOriginTransferSessionID(session *originTransferSession) string {
	if session == nil {
		return ""
	}
	basis := ""
	if session.Prepared != nil {
		basis = fallbackTransferSessionSeed(strings.TrimSpace(session.Prepared.RequestID), session.TotalLength)
		if basis == "" {
			basis = strings.TrimSpace(session.Prepared.MappingID) + "|" + strings.TrimSpace(session.Prepared.Method) + "|" + safePath(session.Prepared) + "?" + safeRawQuery(session.Prepared)
		}
	}
	if basis == "" {
		basis = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return compactTransferSessionID(basis)
}

func compactTransferSessionID(seed string) string {
	trimmed := strings.TrimSpace(seed)
	if trimmed == "" {
		trimmed = time.Now().UTC().Format(time.RFC3339Nano)
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(trimmed))
	return fmt.Sprintf("ts-%x", h.Sum64())
}

func (r *originTransferRuntime) put(session *originTransferSession) string {
	if r == nil || session == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.TrimSpace(session.ID) == "" {
		session.ID = fallbackOriginTransferSessionID(session)
	}
	now := time.Now().UTC()
	if session.CreatedAt.IsZero() {
		session.CreatedAt = now
	}
	session.LastAccessAt = now
	r.sessions[session.ID] = session
	return session.ID
}

func (r *originTransferRuntime) get(id string) (*originTransferSession, bool) {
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

func (r *originTransferRuntime) delete(id string) {
	if r == nil || strings.TrimSpace(id) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, strings.TrimSpace(id))
}

func probeOriginTransfer(ctx context.Context, executor Executor, prepared *PreparedRequest, chunkBytes int64) (*originTransferSession, error) {
	if executor == nil || prepared == nil {
		return nil, fmt.Errorf("origin transfer probe is not configured")
	}
	head := prepared.CloneShallow()
	head.Method = http.MethodHead
	head.Headers.Del("Range")
	head.CompactedHeaders.Del("Range")
	head.Headers.Set(InternalRangeFetchHeader, "true")
	head.CompactedHeaders.Set(InternalRangeFetchHeader, "true")
	head.MaxResponseBodyBytes = 1024
	resp, err := executor.Execute(ctx, head)
	if err == nil && resp != nil {
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		if total := parseContentLength(resp.Header.Get("Content-Length")); total > 0 && strings.EqualFold(strings.TrimSpace(resp.Header.Get("Accept-Ranges")), "bytes") {
			return &originTransferSession{Prepared: prepared.CloneShallow(), TotalLength: total, ContentType: strings.TrimSpace(resp.Header.Get("Content-Type")), ETag: strings.TrimSpace(resp.Header.Get("ETag")), LastModified: strings.TrimSpace(resp.Header.Get("Last-Modified")), AcceptRanges: true}, nil
		}
	}
	probe := prepared.CloneShallow()
	probe.Method = http.MethodGet
	probe.Headers.Set("Range", fmt.Sprintf("bytes=0-%d", maxInt64(chunkBytes, 16*1024)-1))
	probe.CompactedHeaders.Set("Range", probe.Headers.Get("Range"))
	probe.Headers.Set(InternalRangeFetchHeader, "true")
	probe.CompactedHeaders.Set(InternalRangeFetchHeader, "true")
	probe.MaxResponseBodyBytes = maxInt64(chunkBytes, 16*1024) + 4096
	resp, err = executor.Execute(ctx, probe)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	total, ok := parseContentRangeTotal(resp.Header.Get("Content-Range"))
	if !ok || total <= 0 {
		return nil, fmt.Errorf("range probe did not return total length")
	}
	return &originTransferSession{Prepared: prepared.CloneShallow(), TotalLength: total, ContentType: strings.TrimSpace(resp.Header.Get("Content-Type")), ETag: strings.TrimSpace(resp.Header.Get("ETag")), LastModified: strings.TrimSpace(resp.Header.Get("Last-Modified")), AcceptRanges: true}, nil
}

func buildOriginTransferOpenResponse(requestID, mappingID, sessionID string, session *originTransferSession) *http.Response {
	headers := make(http.Header)
	headers.Set(transferSessionIDHeader, strings.TrimSpace(sessionID))
	headers.Set(transferDirectionHeader, transferDirectionDownload)
	applySessionControlToHTTPHeader(headers, buildSessionOpenAck(requestID, sessionID, 0))
	totalLength := int64(0)
	if session != nil {
		totalLength = session.TotalLength
		if session.TotalLength > 0 {
			headers.Set(transferTotalLengthHeader, strconv.FormatInt(session.TotalLength, 10))
		}
		if strings.TrimSpace(session.ContentType) != "" {
			headers.Set("Content-Type", strings.TrimSpace(session.ContentType))
		}
		if strings.TrimSpace(session.ETag) != "" {
			headers.Set("ETag", strings.TrimSpace(session.ETag))
		}
		if strings.TrimSpace(session.LastModified) != "" {
			headers.Set("Last-Modified", strings.TrimSpace(session.LastModified))
		}
		if session.AcceptRanges {
			headers.Set("Accept-Ranges", "bytes")
		}
	}
	payload := []byte(fmt.Sprintf(`{"request_id":%q,"mapping_id":%q,"transfer_session_id":%q,"total_length":%d}`+"\n", requestID, mappingID, sessionID, totalLength))
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: headers, Body: io.NopCloser(strings.NewReader(string(payload))), ContentLength: int64(len(payload))}
}

func buildOriginTransferCloseResponse(requestID, sessionID string) *http.Response {
	payload := []byte("{}\n")
	headers := make(http.Header)
	applySessionControlToHTTPHeader(headers, buildSessionCloseAck(requestID, sessionID))
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: headers, Body: io.NopCloser(strings.NewReader(string(payload))), ContentLength: int64(len(payload))}
}

func (r *originTransferRuntime) pruneExpired(now time.Time, maxIdle time.Duration) int {
	if r == nil || maxIdle <= 0 {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	removed := 0
	for id, item := range r.sessions {
		if item == nil || now.Sub(item.LastAccessAt) > maxIdle {
			if item != nil && item.DataPlaneCancel != nil {
				item.DataPlaneCancel()
			}
			delete(r.sessions, id)
			removed++
		}
	}
	return removed
}
