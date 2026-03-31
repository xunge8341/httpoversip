package handler

import (
	"bytes"
	"testing"

	"httpoversip/transport"
)

func TestFECHandlerEncodeAndRepair(t *testing.T) {
	h := NewFECHandler(4, 2)
	packet := &transport.Packet{Payload: []byte("hello-world-fec-test-payload"), Attrs: map[string]any{transport.AttrFECMode: "encode"}}
	if err := h.Handle(&transport.Context{}, packet); err != nil {
		t.Fatalf("encode failed: %v", err)
	}
	want := append([]byte(nil), packet.Payload...)
	packet.Attrs[transport.AttrFECMode] = "repair"
	packet.Attrs[attrFECRepairMissing] = []int{1}
	if err := h.Handle(&transport.Context{}, packet); err != nil {
		t.Fatalf("repair failed: %v", err)
	}
	if !bytes.Equal(packet.Payload, want) {
		t.Fatalf("payload mismatch got=%q want=%q", string(packet.Payload), string(want))
	}
}
