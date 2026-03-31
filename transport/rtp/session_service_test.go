package rtp

import (
	"testing"

	"httpoversip/transport"
)

func TestSessionServiceTracksInviteAckAndRTP(t *testing.T) {
	service := NewSessionService(nil)
	invite := &transport.Packet{
		Protocol:  transport.ProtocolSIP,
		Codec:     transport.CodecSIP,
		MappingID: "exp-1",
		PeerAddr:  "10.0.0.20:5060",
		Headers: map[string][]string{
			"Call-ID": {"call-1"},
			"CSeq":    {"1 INVITE"},
		},
		Attrs: map[string]any{
			transport.AttrMessageType: "request",
			transport.AttrMethod:      "INVITE",
		},
		Payload: []byte("c=IN IP4 10.0.0.20\nm=video 30000 RTP/AVP 96\n"),
	}
	if err := service.HandleSIPPacket(invite); err != nil {
		t.Fatalf("handle invite: %v", err)
	}
	ack := &transport.Packet{
		Protocol:  transport.ProtocolSIP,
		Codec:     transport.CodecSIP,
		MappingID: "exp-1",
		PeerAddr:  "10.0.0.20:5060",
		Headers: map[string][]string{
			"Call-ID": {"call-1"},
			"CSeq":    {"1 ACK"},
		},
		Attrs: map[string]any{
			transport.AttrMessageType: "request",
			transport.AttrMethod:      "ACK",
		},
	}
	if err := service.HandleSIPPacket(ack); err != nil {
		t.Fatalf("handle ack: %v", err)
	}
	service.ObserveRTPPacket(&transport.Packet{Protocol: transport.ProtocolRTP, MappingID: "exp-1", PeerAddr: "10.0.0.20:30000"}, 1200, true)
	snapshots := service.Snapshot()
	if len(snapshots) != 1 {
		t.Fatalf("unexpected snapshot count %d", len(snapshots))
	}
	if snapshots[0].State != SessionEstablished {
		t.Fatalf("unexpected session state %s", snapshots[0].State)
	}
	if snapshots[0].AccessUnits != 1 {
		t.Fatalf("unexpected access units %d", snapshots[0].AccessUnits)
	}
}
