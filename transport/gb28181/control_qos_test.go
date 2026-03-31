package gb28181

import (
	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	"testing"
)

func TestApplyTunnelControlQoS_PrioritizesOpenAckChain(t *testing.T) {
	pkt := &transport.Packet{Attrs: map[string]any{}}
	pkt.EnsureInitialized()
	applyTunnelControlQoS(pkt, gb28181profile.DeviceControl{TunnelStage: "RequestTransferOpen"})
	if got := transport.AttrBool(pkt.Attrs, transport.AttrReliable); got {
		t.Fatalf("RequestTransferOpen reliable=%v, want false", got)
	}
	if got := transport.AttrInt(pkt.Attrs, transport.AttrPriority, 99); got != 1 {
		t.Fatalf("RequestTransferOpen priority=%d, want 1", got)
	}
}

func TestApplyTunnelControlQoS_LeavesChunkReliable(t *testing.T) {
	pkt := &transport.Packet{Attrs: map[string]any{}}
	pkt.EnsureInitialized()
	applyTunnelControlQoS(pkt, gb28181profile.DeviceControl{TunnelStage: "RequestUploadTransferChunk"})
	if got := transport.AttrBool(pkt.Attrs, transport.AttrReliable); !got {
		t.Fatalf("RequestUploadTransferChunk reliable=%v, want true", got)
	}
}
