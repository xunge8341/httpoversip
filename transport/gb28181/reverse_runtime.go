package gb28181

import (
	"context"
	"fmt"
	"strings"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func (s *Service) TriggerReverseIntentInvite(ctx context.Context, sender TunnelPacketSender, intent ReverseProxyIntent) error {
	if s == nil {
		return fmt.Errorf("nil gb28181 service")
	}
	if sender == nil {
		s.MarkReverseProxyIntentInviteStatus(intent.IntentID, "invite_sender_missing", "sender is nil")
		return fmt.Errorf("tunnel sender is not configured")
	}
	if !s.cfg.AutoReverseInvite {
		s.MarkReverseProxyIntentInviteStatus(intent.IntentID, "invite_disabled", "auto reverse invite disabled")
		return nil
	}
	peer, ok := s.FindPeer(intent.PeerDeviceID)
	if !ok {
		s.MarkReverseProxyIntentInviteStatus(intent.IntentID, "invite_peer_missing", "peer is not available")
		return fmt.Errorf("reverse invite peer is not available device=%s", strings.TrimSpace(intent.PeerDeviceID))
	}
	control := buildReverseIntentPullControl(intent)
	packet, err := s.BuildTunnelPacket(peer, control)
	if err != nil {
		s.MarkReverseProxyIntentInviteStatus(intent.IntentID, "invite_build_failed", err.Error())
		return err
	}
	if err := sender.EnqueueSend(ctx, packet); err != nil {
		s.MarkReverseProxyIntentInviteStatus(intent.IntentID, "invite_send_failed", err.Error())
		return err
	}
	s.MarkReverseProxyIntentInviteStatus(intent.IntentID, "invite_sent", "")
	return nil
}

func buildReverseIntentPullControl(intent ReverseProxyIntent) gb28181profile.DeviceControl {
	requestID := strings.TrimSpace(intent.RequestID)
	if requestID == "" {
		requestID = strings.TrimSpace(intent.IntentID)
	}
	return gb28181profile.DeviceControl{
		CmdType:         "DeviceControl",
		TunnelStage:     TunnelStageRequestIntentPull,
		RequestID:       requestID,
		IntentID:        strings.TrimSpace(intent.IntentID),
		RelatedCode:     strings.TrimSpace(intent.ResourceCode),
		Method:          strings.TrimSpace(intent.Method),
		RequestPath:     strings.TrimSpace(intent.RequestPath),
		PendingWindowMS: intent.PendingWindow,
	}
}

func reverseResourceMappingID(resourceCode string) string {
	trimmed := strings.TrimSpace(resourceCode)
	if trimmed == "" {
		return ""
	}
	return "resource." + trimmed
}
