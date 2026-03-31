package hostbuilder

import (
	"fmt"
	"strings"

	"httpoversip/gateway/session"
	gb28181service "httpoversip/transport/gb28181"
)

type sessionBindingObserver struct {
	registry *session.Registry
}

func newSessionBindingObserver(registry *session.Registry) gb28181service.Observer {
	if registry == nil {
		return nil
	}

	return &sessionBindingObserver{registry: registry}
}

func (o *sessionBindingObserver) OnPeerRegistered(peer gb28181service.PeerState) {
	if o == nil || o.registry == nil {
		return
	}

	deviceID := strings.TrimSpace(peer.DeviceID)
	if deviceID == "" {
		return
	}

	o.registry.Bind(deviceID, transportIDFromPeer(peer))
}

func (o *sessionBindingObserver) OnPeerUnregistered(deviceID string) {
	if o == nil || o.registry == nil {
		return
	}

	o.registry.Unbind(strings.TrimSpace(deviceID))
}

func transportIDFromPeer(peer gb28181service.PeerState) string {
	parts := []string{
		strings.TrimSpace(peer.Transport),
		strings.TrimSpace(peer.CallbackAddr),
		strings.TrimSpace(peer.RemoteAddr),
	}

	trimmed := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		trimmed = append(trimmed, part)
	}

	if len(trimmed) == 0 {
		return strings.TrimSpace(peer.DeviceID)
	}

	return fmt.Sprintf("%s", strings.Join(trimmed, "|"))
}
