package handler

import "httpoversip/transport"

type QoSHandler struct{}

func NewQoSHandler() *QoSHandler   { return &QoSHandler{} }
func (h *QoSHandler) Name() string { return "qos_handler" }
func (h *QoSHandler) Handle(_ *transport.Context, packet *transport.Packet) error {
	transport.ApplyQoSDefaults(packet)
	return nil
}
