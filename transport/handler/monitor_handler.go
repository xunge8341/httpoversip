package handler

import (
	"sync/atomic"
	"time"

	"httpoversip/transport"
)

type MonitorHandler struct {
	ingress uint64
	egress  uint64
	bytes   uint64
	latency uint64
	samples uint64
}

func NewMonitorHandler() *MonitorHandler { return &MonitorHandler{} }
func (h *MonitorHandler) Name() string   { return "monitor_handler" }

func (h *MonitorHandler) Handle(ctx *transport.Context, packet *transport.Packet) error {
	if packet.Direction == transport.DirectionIngress {
		atomic.AddUint64(&h.ingress, 1)
	} else {
		atomic.AddUint64(&h.egress, 1)
	}
	atomic.AddUint64(&h.bytes, uint64(len(packet.Payload)))
	atomic.AddUint64(&h.latency, uint64(time.Since(ctx.BeginAt)))
	atomic.AddUint64(&h.samples, 1)
	return nil
}
