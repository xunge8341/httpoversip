package transport

import (
	"strings"
	"testing"

	"httpoversip/transport/channel"
)

func TestEgressWireBudgetUDP(t *testing.T) {
	packet := &Packet{Protocol: ProtocolRTP, Transport: "udp", RawFrame: make([]byte, 120)}
	budget := egressWireBudget(channel.Options{Network: "udp", MTU: 150}, packet)
	if budget != 122 {
		t.Fatalf("unexpected budget: %d", budget)
	}
}

func TestEgressWireBudgetUDPReservesBoundaryAppendBytes(t *testing.T) {
	packet := &Packet{Protocol: ProtocolRTP, Transport: "udp", RawFrame: make([]byte, 120)}
	budget := egressWireBudget(channel.Options{Network: "udp", MTU: 1500, BoundaryAppendReserveBytes: 256}, packet)
	if budget != 1216 {
		t.Fatalf("unexpected budget with reserve: %d", budget)
	}
}

func TestEngineEnforceEgressWireBudgetRejectsOversizeUDPFrame(t *testing.T) {
	engine := NewEngine()
	opts := engine.ChannelOptions()
	opts.Network = "udp"
	opts.MTU = 100
	engine.SetChannelOptions(opts)
	packet := &Packet{Protocol: ProtocolRTP, Transport: "udp", RawFrame: make([]byte, 90)}
	if err := engine.enforceEgressWireBudget(packet); err == nil {
		t.Fatal("expected mtu budget error")
	} else if !strings.Contains(err.Error(), "mtu_budget") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEngineEnforceEgressWireBudgetAllowsWithinBudget(t *testing.T) {
	engine := NewEngine()
	opts := engine.ChannelOptions()
	opts.Network = "udp"
	opts.MTU = 100
	engine.SetChannelOptions(opts)
	packet := &Packet{Protocol: ProtocolRTP, Transport: "udp", RawFrame: make([]byte, 72)}
	if err := engine.enforceEgressWireBudget(packet); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
