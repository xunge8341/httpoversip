package repository

import (
	"context"
	"testing"

	"httpoversip/gateway/domain"
	gb28181service "httpoversip/transport/gb28181"
)

func TestRuntimeProxyMappingRepositoryProjectsRemoteCatalogAsEnabledFormalMapping(t *testing.T) {
	repo := NewMemoryRuntimeConfigRepository(domain.RuntimeConfig{
		Topology:  domain.Topology{Nodes: []domain.Node{{ID: "peer-1", Role: domain.NodePeer, Enabled: true, DeviceID: "34020000001320000001"}}},
		Resources: []domain.Resource{{ResourceCode: "R1", Name: "resource-1", Enabled: true, TargetURL: "http://198.51.100.10:8080", Methods: []string{"GET"}, ResponseMode: domain.ResponseInline}},
		Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto},
	}, RuntimeConfigMetadata{})
	projected := NewRuntimeProxyMappingRepository(repo).WithRemoteCatalogProvider(func() []gb28181service.RemoteCatalogResource {
		return []gb28181service.RemoteCatalogResource{{PeerDeviceID: "34020000001320000001", ResourceCode: "CAMERA001", Name: "camera-1", MethodList: "POST", ResponseMode: "inline"}}
	})
	item, ok, err := projected.GetMapping(context.Background(), "catalog.CAMERA001")
	if err != nil {
		t.Fatalf("get mapping: %v", err)
	}
	if !ok {
		t.Fatalf("expected remote catalog mapping")
	}
	if !item.Enabled || item.RequestStrategy != "reverse_notify" || item.TunnelTargetMappingID != "resource.CAMERA001" {
		t.Fatalf("unexpected mapping projection: %+v", item)
	}
}
