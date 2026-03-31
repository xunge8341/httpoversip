package proxy

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type sessionOpenDedupKey struct {
	RequestID string
	SessionID string
	Method    string
	Path      string
	RawQuery  string
}

type sessionOpenDedupEntry struct {
	Key        sessionOpenDedupKey
	StatusCode int
	Headers    http.Header
	CreatedAt  time.Time
}

type sessionOpenDedupRuntime struct {
	mu      sync.Mutex
	entries map[string]sessionOpenDedupEntry
}

func newSessionOpenDedupRuntime() *sessionOpenDedupRuntime {
	return &sessionOpenDedupRuntime{entries: map[string]sessionOpenDedupEntry{}}
}

func buildSessionOpenDedupKey(control gb28181profile.DeviceControl, sessionID string) sessionOpenDedupKey {
	return sessionOpenDedupKey{
		RequestID: strings.TrimSpace(control.RequestID),
		SessionID: firstNonEmpty(strings.TrimSpace(sessionID), sessionControlFromControl(control).SessionID, derivedReliableSessionID(control.RequestID)),
		Method:    strings.TrimSpace(control.Method),
		Path:      strings.TrimSpace(control.RequestPath),
		RawQuery:  strings.TrimSpace(control.RawQuery),
	}
}

func (k sessionOpenDedupKey) String() string {
	return fmt.Sprintf("%s|%s|%s|%s?%s", k.RequestID, k.SessionID, k.Method, k.Path, k.RawQuery)
}

func (r *sessionOpenDedupRuntime) Find(key sessionOpenDedupKey) (sessionOpenDedupEntry, bool) {
	if r == nil || strings.TrimSpace(key.RequestID) == "" || strings.TrimSpace(key.SessionID) == "" {
		return sessionOpenDedupEntry{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[key.String()]
	return entry, ok
}

func (r *sessionOpenDedupRuntime) Store(key sessionOpenDedupKey, args ...any) {
	if r == nil || strings.TrimSpace(key.RequestID) == "" || strings.TrimSpace(key.SessionID) == "" {
		return
	}
	statusCode := http.StatusOK
	headers := http.Header{}
	if len(args) == 1 {
		if resp, ok := args[0].(*http.Response); ok && resp != nil {
			if resp.StatusCode > 0 {
				statusCode = resp.StatusCode
			}
			headers = resp.Header.Clone()
		}
	} else if len(args) >= 2 {
		if code, ok := args[0].(int); ok && code > 0 {
			statusCode = code
		}
		if h, ok := args[1].(http.Header); ok && h != nil {
			headers = h.Clone()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries[key.String()] = sessionOpenDedupEntry{
		Key:        key,
		StatusCode: statusCode,
		Headers:    headers,
		CreatedAt:  time.Now().UTC(),
	}
}

func (e sessionOpenDedupEntry) CloneHTTPResponse() *http.Response {
	payload := []byte("{}\n")
	statusCode := e.StatusCode
	if statusCode <= 0 {
		statusCode = http.StatusOK
	}
	return &http.Response{
		StatusCode:    statusCode,
		Status:        fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)),
		Header:        e.Headers.Clone(),
		Body:          io.NopCloser(strings.NewReader(string(payload))),
		ContentLength: int64(len(payload)),
	}
}
