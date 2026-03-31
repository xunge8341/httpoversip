package rtp

import (
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"httpoversip/transport"
)

type SessionState string

const (
	SessionInviting    SessionState = "inviting"
	SessionAwaitingACK SessionState = "awaiting_ack"
	SessionEstablished SessionState = "established"
	SessionCancelling  SessionState = "cancelling"
	SessionTerminated  SessionState = "terminated"
)

type SessionSnapshot struct {
	CallID          string       `json:"call_id"`
	MappingID       string       `json:"mapping_id,omitempty"`
	PeerAddr        string       `json:"peer_addr,omitempty"`
	RemoteMediaIP   string       `json:"remote_media_ip,omitempty"`
	RemoteMediaPort int          `json:"remote_media_port,omitempty"`
	State           SessionState `json:"state"`
	LastMethod      string       `json:"last_method,omitempty"`
	LastStatusCode  int          `json:"last_status_code,omitempty"`
	Packets         uint64       `json:"packets"`
	Bytes           uint64       `json:"bytes"`
	AccessUnits     uint64       `json:"access_units"`
	UpdatedAt       time.Time    `json:"updated_at"`
	StartedAt       time.Time    `json:"started_at"`
}

type sipSession struct {
	callID          string
	mappingID       string
	peerAddr        string
	remoteMediaIP   string
	remoteMediaPort int
	state           SessionState
	lastMethod      string
	lastStatusCode  int
	packets         uint64
	bytes           uint64
	accessUnits     uint64
	updatedAt       time.Time
	startedAt       time.Time
}

type SessionService struct {
	mu       sync.RWMutex
	logger   *slog.Logger
	sessions map[string]*sipSession
}

func NewSessionService(logger *slog.Logger) *SessionService {
	if logger == nil {
		logger = slog.Default()
	}
	return &SessionService{
		logger:   logger,
		sessions: make(map[string]*sipSession, 64),
	}
}

func (s *SessionService) HandleSIPPacket(packet *transport.Packet) error {
	if packet == nil {
		return fmt.Errorf("nil sip packet")
	}
	callID := strings.TrimSpace(packet.Header("Call-ID"))
	if callID == "" {
		return nil
	}
	method := sipMethod(packet)
	messageType := strings.ToLower(strings.TrimSpace(transport.AttrString(packet.Attrs, transport.AttrMessageType)))
	statusCode := transport.AttrInt(packet.Attrs, transport.AttrStatusCode, 0)
	mediaIP, mediaPort := parseRemoteMedia(packet.Payload)
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	session := s.sessions[callID]
	if session == nil {
		session = &sipSession{
			callID:    callID,
			mappingID: packet.MappingID,
			peerAddr:  packet.PeerAddr,
			state:     SessionInviting,
			startedAt: now,
			updatedAt: now,
		}
		s.sessions[callID] = session
	}
	if session.mappingID == "" {
		session.mappingID = packet.MappingID
	}
	if session.peerAddr == "" {
		session.peerAddr = packet.PeerAddr
	}
	if mediaIP != "" {
		session.remoteMediaIP = mediaIP
	}
	if mediaPort > 0 {
		session.remoteMediaPort = mediaPort
	}
	if method != "" {
		session.lastMethod = method
	}
	if statusCode > 0 {
		session.lastStatusCode = statusCode
	}

	switch messageType {
	case "request":
		s.applyRequestState(session, method)
	case "response":
		s.applyResponseState(session, method, statusCode)
	}
	session.updatedAt = now
	return nil
}

func (s *SessionService) ObserveRTPPacket(packet *transport.Packet, bytes int, accessUnit bool) {
	if s == nil || packet == nil {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, session := range s.sessions {
		if session == nil {
			continue
		}
		if packet.MappingID != "" && session.mappingID != "" && packet.MappingID != session.mappingID {
			continue
		}
		if !matchesRTPPeer(session, packet.PeerAddr) {
			continue
		}
		session.packets++
		session.bytes += uint64(bytes)
		if accessUnit {
			session.accessUnits++
			if session.state != SessionTerminated {
				session.state = SessionEstablished
			}
		}
		session.updatedAt = now
		break
	}
}

func (s *SessionService) Snapshot() []SessionSnapshot {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]SessionSnapshot, 0, len(s.sessions))
	for _, session := range s.sessions {
		if session == nil {
			continue
		}
		items = append(items, SessionSnapshot{
			CallID:          session.callID,
			MappingID:       session.mappingID,
			PeerAddr:        session.peerAddr,
			RemoteMediaIP:   session.remoteMediaIP,
			RemoteMediaPort: session.remoteMediaPort,
			State:           session.state,
			LastMethod:      session.lastMethod,
			LastStatusCode:  session.lastStatusCode,
			Packets:         session.packets,
			Bytes:           session.bytes,
			AccessUnits:     session.accessUnits,
			UpdatedAt:       session.updatedAt,
			StartedAt:       session.startedAt,
		})
	}
	return items
}

func (s *SessionService) PruneIdle(idle time.Duration) {
	if s == nil || idle <= 0 {
		return
	}
	deadline := time.Now().Add(-idle)
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, session := range s.sessions {
		if session == nil {
			delete(s.sessions, key)
			continue
		}
		if session.updatedAt.Before(deadline) {
			delete(s.sessions, key)
		}
	}
}

func (s *SessionService) applyRequestState(session *sipSession, method string) {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "INVITE":
		session.state = SessionInviting
	case "ACK":
		if session.state != SessionTerminated {
			session.state = SessionEstablished
		}
	case "BYE", "CANCEL":
		session.state = SessionCancelling
	}
}

func (s *SessionService) applyResponseState(session *sipSession, method string, statusCode int) {
	if statusCode >= 200 && statusCode < 300 {
		switch strings.ToUpper(strings.TrimSpace(method)) {
		case "INVITE":
			session.state = SessionAwaitingACK
		case "BYE", "CANCEL":
			session.state = SessionTerminated
		}
		return
	}
	if statusCode >= 300 {
		session.state = SessionTerminated
	}
}

func sipMethod(packet *transport.Packet) string {
	method := transport.AttrString(packet.Attrs, transport.AttrMethod)
	if method != "" {
		return method
	}
	cseq := strings.TrimSpace(packet.Header("CSeq"))
	parts := strings.Fields(cseq)
	if len(parts) >= 2 {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

func parseRemoteMedia(body []byte) (string, int) {
	if len(body) == 0 {
		return "", 0
	}
	lines := strings.Split(string(body), "\n")
	mediaIP := ""
	mediaPort := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "c="):
			parts := strings.Fields(trimmed)
			if len(parts) >= 3 {
				mediaIP = strings.TrimSpace(parts[2])
			}
		case strings.HasPrefix(trimmed, "m="):
			parts := strings.Fields(trimmed)
			if len(parts) >= 2 {
				if port, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil && port > 0 {
					mediaPort = port
				}
			}
		}
	}
	return mediaIP, mediaPort
}

func matchesRTPPeer(session *sipSession, peerAddr string) bool {
	if session == nil {
		return false
	}
	peerHost, peerPort := splitAddr(peerAddr)
	if session.remoteMediaIP != "" {
		if session.remoteMediaIP != peerHost {
			return false
		}
		if session.remoteMediaPort > 0 && peerPort > 0 && session.remoteMediaPort != peerPort {
			return false
		}
		return true
	}
	if session.peerAddr == "" {
		return false
	}
	sessionHost, _ := splitAddr(session.peerAddr)
	return sessionHost != "" && sessionHost == peerHost
}

func splitAddr(value string) (string, int) {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(value))
	if err != nil {
		return strings.TrimSpace(value), 0
	}
	port, _ := strconv.Atoi(strings.TrimSpace(portStr))
	return host, port
}
