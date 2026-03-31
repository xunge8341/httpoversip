package repository

import (
	"testing"

	"httpoversip/gateway/domain"
)

func TestResourceToMappingNormalizesPrefixedResourceCode(t *testing.T) {
	resource := domain.Resource{ResourceCode: "resource.lan.secure.http.16888", TargetURL: "http://127.0.0.1:80", Enabled: true, Methods: []string{"GET"}}
	mapping, ok := resourceToMapping(resource, domain.Topology{Nodes: []domain.Node{{ID: "peer-1", Role: domain.NodePeer, Enabled: true, DeviceID: "34020000001320000001"}}})
	if !ok {
		t.Fatal("expected mapping")
	}
	if got := mapping.MappingID; got != "resource.lan.secure.http.16888" {
		t.Fatalf("mapping id=%q", got)
	}
	if got := mapping.TunnelTargetMappingID; got != "resource.lan.secure.http.16888" {
		t.Fatalf("tunnel target mapping id=%q", got)
	}
}
