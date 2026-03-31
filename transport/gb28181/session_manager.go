package gb28181

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

type SessionManager struct {
	service              *Service
	registrar            *Registrar
	logger               *slog.Logger
	lastRegisterAttempt  time.Time
	lastHeartbeatAttempt time.Time
}

func NewSessionManager(service *Service, sender TunnelPacketSender, logger *slog.Logger) *SessionManager {
	if logger == nil {
		logger = slog.Default()
	}
	return &SessionManager{service: service, registrar: NewRegistrar(service, sender, logger), logger: logger}
}

func (m *SessionManager) Run(ctx context.Context) {
	if m == nil || m.service == nil || m.registrar == nil {
		return
	}
	local := m.service.LocalNode()
	if !strings.Contains(strings.ToLower(strings.TrimSpace(local.NodeID)), "downstream") {
		m.logger.Info("gb28181 session manager skipped active register role", "local_node_id", local.NodeID)
		return
	}
	registerTicker := time.NewTicker(2 * time.Second)
	heartbeatTicker := time.NewTicker(m.service.Config().HeartbeatInterval)
	defer registerTicker.Stop()
	defer heartbeatTicker.Stop()
	m.logger.Info("gb28181 session manager started", "local_node_id", local.NodeID, "device_id", local.DeviceID)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-registerTicker.C:
			if m.shouldRegisterNow(now.UTC()) {
				m.tryRegister(ctx)
			}
		case now := <-heartbeatTicker.C:
			if m.isRegisteredFresh(now.UTC()) {
				m.tryHeartbeat(ctx)
			}
		}
	}
}

func (m *SessionManager) shouldRegisterNow(now time.Time) bool {
	configured, err := m.registrar.targetPeer()
	if err != nil {
		return true
	}
	peer, ok := m.service.FindPeer(strings.TrimSpace(configured.DeviceID))
	if !ok {
		return true
	}
	if peer.LastRegisterAt.IsZero() || peer.RegisterExpiresAt.IsZero() {
		return true
	}
	renewBefore := m.service.Config().RegisterRenewBefore
	return now.Add(renewBefore).After(peer.RegisterExpiresAt)
}

func (m *SessionManager) isRegisteredFresh(now time.Time) bool {
	configured, err := m.registrar.targetPeer()
	if err != nil {
		return false
	}
	peer, ok := m.service.FindPeer(strings.TrimSpace(configured.DeviceID))
	if !ok {
		return false
	}
	return !peer.RegisterExpiresAt.IsZero() && now.Before(peer.RegisterExpiresAt)
}

func (m *SessionManager) tryRegister(ctx context.Context) {
	m.lastRegisterAttempt = time.Now().UTC()
	if err := m.registrar.Register(ctx); err != nil {
		m.logger.Warn("gb28181 active register failed", "error", err)
		return
	}
	m.logger.Info("gb28181 active register queued")
}

func (m *SessionManager) tryHeartbeat(ctx context.Context) {
	m.lastHeartbeatAttempt = time.Now().UTC()
	if err := m.registrar.Heartbeat(ctx); err != nil {
		m.logger.Warn("gb28181 active keepalive failed", "error", err)
		return
	}
	m.logger.Info("gb28181 active keepalive queued")
}
