package rtp

import (
	"testing"

	"httpoversip/transport"
	codecrtp "httpoversip/transport/codec-rtp"
)

func TestServiceHandlePacketBuildsStreamSnapshot(t *testing.T) {
	service := NewService(DefaultOptions(), nil)
	packet := &transport.Packet{
		Protocol: transport.ProtocolRTP,
		Payload:  []byte{0x00, 0x00, 0x01, 0xBA},
		Attrs: map[string]any{
			codecrtp.MetaVersion:        uint8(2),
			codecrtp.MetaPayloadType:    uint8(96),
			codecrtp.MetaSequenceNumber: uint16(100),
			codecrtp.MetaTimestamp:      uint32(9000),
			codecrtp.MetaSSRC:           uint32(1001),
		},
		PeerAddr:  "10.0.0.1:15060",
		MappingID: "exp-a",
	}
	if err := service.HandlePacket(packet); err != nil {
		t.Fatalf("HandlePacket() error = %v", err)
	}
	snapshot := service.Snapshot()
	if snapshot.StreamCount != 1 {
		t.Fatalf("StreamCount = %d, want 1", snapshot.StreamCount)
	}
	if len(snapshot.Streams) != 1 {
		t.Fatalf("len(Streams) = %d, want 1", len(snapshot.Streams))
	}
	if snapshot.Streams[0].SSRC != 1001 {
		t.Fatalf("SSRC = %d, want 1001", snapshot.Streams[0].SSRC)
	}
}
