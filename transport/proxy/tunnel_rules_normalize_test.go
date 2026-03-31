package proxy

import (
	"testing"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestNormalizeResourceMappingIdentifier(t *testing.T) {
	cases := map[string]string{
		"lan.secure.http.16888":                   "resource.lan.secure.http.16888",
		"resource.lan.secure.http.16888":          "resource.lan.secure.http.16888",
		"resource.resource.lan.secure.http.16888": "resource.lan.secure.http.16888",
	}
	for in, want := range cases {
		if got := NormalizeResourceMappingIdentifier(in); got != want {
			t.Fatalf("NormalizeResourceMappingIdentifier(%q)=%q want %q", in, got, want)
		}
	}
}

func TestPreparedTunnelRelatedCodeNormalizesResourcePrefix(t *testing.T) {
	prepared := &PreparedRequest{MappingID: "exp-lan-secure-http-16888", Mapping: Mapping{ResourceCode: "resource.lan.secure.http.16888", TunnelTargetMappingID: "resource.resource.lan.secure.http.16888"}}
	if got := preparedTunnelRelatedCode(prepared); got != "resource.lan.secure.http.16888" {
		t.Fatalf("preparedTunnelRelatedCode()=%q", got)
	}
}

func TestInboundMappingIdentifierNormalizesResourcePrefix(t *testing.T) {
	control := gb28181profile.DeviceControl{RelatedCode: "resource.resource.lan.secure.http.16888"}
	if got := inboundMappingIdentifier(control); got != "resource.lan.secure.http.16888" {
		t.Fatalf("inboundMappingIdentifier()=%q", got)
	}
}
