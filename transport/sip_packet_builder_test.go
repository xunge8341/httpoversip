package transport

import "testing"

func TestBuildSIPResponsePacketCopiesDialogHeaders(t *testing.T) {
	request := &Packet{Protocol: ProtocolSIP, Codec: CodecSIP, Profile: ProfileGB28181, Headers: map[string][]string{"Via": {"SIP/2.0/UDP 127.0.0.1:5060"}, "From": {"<sip:34020000001320000001@3402000000>"}, "To": {"<sip:34020000002000000001@3402000000>"}, "Call-ID": {"call-1"}, "CSeq": {"1 MESSAGE"}}, Attrs: map[string]any{}}
	response, err := BuildSIPResponsePacket(request, 200, "OK")
	if err != nil {
		t.Fatalf("BuildSIPResponsePacket() error = %v", err)
	}
	if response.Protocol != ProtocolSIP {
		t.Fatalf("response protocol = %q, want %q", response.Protocol, ProtocolSIP)
	}
	if response.Profile != ProfileGB28181 {
		t.Fatalf("response profile = %q, want %q", response.Profile, ProfileGB28181)
	}
	if got := response.Header("Call-ID"); got != "call-1" {
		t.Fatalf("response Call-ID = %q, want call-1", got)
	}
	if got := AttrString(response.Attrs, AttrMessageType); got != "response" {
		t.Fatalf("response message_type = %q, want response", got)
	}
}
