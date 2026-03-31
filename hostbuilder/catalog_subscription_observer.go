package hostbuilder

import (
	"context"
	"log/slog"
	"time"

	"httpoversip/transport"
	gb28181service "httpoversip/transport/gb28181"
)

type catalogSubscriptionObserver struct {
	service *gb28181service.Service
	sender  gb28181service.TunnelPacketSender
	logger  *slog.Logger
}

func newCatalogSubscriptionObserver(service *gb28181service.Service, sender *transport.IORuntime, logger *slog.Logger) gb28181service.Observer {
	if logger == nil {
		logger = slog.Default()
	}
	return &catalogSubscriptionObserver{service: service, sender: sender, logger: logger}
}

func (o *catalogSubscriptionObserver) OnPeerRegistered(peer gb28181service.PeerState) {
	if o == nil || o.service == nil || o.sender == nil {
		return
	}
	if !o.service.ShouldRefreshCatalogSubscription(peer.DeviceID, time.Now().UTC()) {
		return
	}
	packet, err := o.service.BuildCatalogSubscribePacket(peer, o.service.Config().SubscriptionTTL)
	if err != nil {
		o.logger.Warn("gb28181 catalog subscribe build failed", "device_id", peer.DeviceID, "error", err)
		return
	}
	o.service.MarkCatalogSubscriptionRequested(peer.DeviceID, o.service.Config().SubscriptionTTL)
	if err := o.sender.EnqueueSend(context.Background(), packet); err != nil {
		o.logger.Warn("gb28181 catalog subscribe send failed", "device_id", peer.DeviceID, "error", err)
		return
	}
	o.logger.Info("gb28181 catalog subscribe queued", "device_id", peer.DeviceID)
}

func (o *catalogSubscriptionObserver) OnPeerUnregistered(deviceID string) {}
