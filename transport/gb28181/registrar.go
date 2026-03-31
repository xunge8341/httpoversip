package gb28181

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

type Registrar struct {
	service         *Service
	sender          TunnelPacketSender
	logger          *slog.Logger
	mu              sync.Mutex
	registerCallIDs map[string]string
	registerCSeq    map[string]int
}

func NewRegistrar(service *Service, sender TunnelPacketSender, logger *slog.Logger) *Registrar {
	if logger == nil {
		logger = slog.Default()
	}
	return &Registrar{service: service, sender: sender, logger: logger, registerCallIDs: map[string]string{}, registerCSeq: map[string]int{}}
}
func (r *Registrar) targetPeer() (ConfiguredPeer, error) {
	if r == nil || r.service == nil {
		return ConfiguredPeer{}, fmt.Errorf("nil registrar service")
	}
	peers := r.service.ListConfiguredPeers()
	if len(peers) == 0 {
		return ConfiguredPeer{}, fmt.Errorf("no configured gb28181 peers")
	}
	for _, peer := range peers {
		if strings.TrimSpace(peer.DeviceID) != "" || strings.TrimSpace(peer.NodeID) != "" {
			return peer, nil
		}
	}
	return ConfiguredPeer{}, fmt.Errorf("no enabled gb28181 peers")
}
func (r *Registrar) nextRegisterDialog(peer ConfiguredPeer) (string, int) {
	key := strings.TrimSpace(peer.DeviceID)
	if key == "" {
		key = strings.TrimSpace(peer.NodeID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	callID := strings.TrimSpace(r.registerCallIDs[key])
	if callID == "" {
		callID = fmt.Sprintf("register-%d", time.Now().UTC().UnixNano())
		r.registerCallIDs[key] = callID
	}
	cseq := r.registerCSeq[key] + 1
	if cseq <= 0 {
		cseq = 1
	}
	r.registerCSeq[key] = cseq
	return callID, cseq
}
func (r *Registrar) Register(ctx context.Context) error {
	peer, err := r.targetPeer()
	if err != nil {
		return err
	}
	packet, err := r.service.BuildRegisterPacket(peer, r.service.Config().RegisterExpires)
	if err != nil {
		return err
	}
	callID, cseq := r.nextRegisterDialog(peer)
	packet.Headers["Call-ID"] = []string{callID}
	packet.Headers["CSeq"] = []string{fmt.Sprintf("%d REGISTER", cseq)}
	if auth := buildRegisterAuthorization(peer, "REGISTER", buildRegistrarRequestURI(peer), cseq); auth != "" {
		packet.Headers["Authorization"] = []string{auth}
	}
	packet.SessionID = callID
	r.logger.Info("gb28181 active register send", "peer_device_id", peer.DeviceID, "peer_addr", firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr), "has_authorization", len(packet.Headers["Authorization"]) > 0)
	return r.sender.EnqueueSend(ctx, packet)
}
func (r *Registrar) Heartbeat(ctx context.Context) error {
	peer, err := r.targetPeer()
	if err != nil {
		return err
	}
	packet, err := r.service.BuildKeepalivePacket(peer)
	if err != nil {
		return err
	}
	r.logger.Info("gb28181 active keepalive send", "peer_device_id", peer.DeviceID, "peer_addr", firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr))
	return r.sender.EnqueueSend(ctx, packet)
}
