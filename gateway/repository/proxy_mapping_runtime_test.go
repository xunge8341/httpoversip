package repository

import (
	"context"
	"testing"

	"httpoversip/gateway/domain"
	gb28181service "httpoversip/transport/gb28181"
)

func TestRuntimeProxyMappingRepositoryProjectsResourcesAndProxyMappings(t *testing.T) {
	repo := NewMemoryRuntimeConfigRepository(domain.RuntimeConfig{
		Topology:      domain.Topology{Nodes: []domain.Node{{ID: "peer-1", Role: domain.NodePeer, Enabled: true, DeviceID: "34020000001320000001"}}},
		Resources:     []domain.Resource{{ResourceCode: "R1", Name: "resource-1", Enabled: true, TargetURL: "http://198.51.100.10:8080", Methods: []string{"GET"}, ResponseMode: domain.ResponseInline}},
		ProxyMappings: []domain.ProxyMappingConfig{{ID: "map1", Enabled: true, Methods: []string{"POST"}, PeerNodeID: "peer-1", ResponseMode: domain.ResponseAuto, ResourceCode: "R1", Entrypoint: domain.ProxyMappingEntrypoint{Listen: ":8086"}}},
		Transport:     domain.Transport{DefaultResponseMode: domain.ResponseAuto},
	}, RuntimeConfigMetadata{})
	projected := NewRuntimeProxyMappingRepository(repo)
	items, err := projected.ListMappings(context.Background())
	if err != nil {
		t.Fatalf("list mappings: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("unexpected mapping count: %d", len(items))
	}
	for _, item := range items {
		if item.MappingID == "map1" {
			if item.IngressListen != ":8086" {
				t.Fatalf("expected ingress listen to project, got %+v", item)
			}
			if item.TargetBaseURL != "http://198.51.100.10:8080" {
				t.Fatalf("expected resource target to project, got %+v", item)
			}
			if item.TunnelTargetMappingID != "resource.R1" {
				t.Fatalf("expected tunnel target mapping to resolve from resource code, got %+v", item)
			}
		}
	}
}

func TestRuntimeProxyMappingRepositoryProjectsRemoteCatalogMappings(t *testing.T) {
	repo := NewMemoryRuntimeConfigRepository(domain.RuntimeConfig{
		Topology:  domain.Topology{Nodes: []domain.Node{{ID: "peer-1", Role: domain.NodePeer, Enabled: true, DeviceID: "34020000001320000001"}}},
		Resources: []domain.Resource{{ResourceCode: "R1", Name: "resource-1", Enabled: true, TargetURL: "http://198.51.100.10:8080", Methods: []string{"GET"}, ResponseMode: domain.ResponseInline}},
		Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto},
	}, RuntimeConfigMetadata{})
	projected := NewRuntimeProxyMappingRepository(repo).WithRemoteCatalogProvider(func() []gb28181service.RemoteCatalogResource {
		return []gb28181service.RemoteCatalogResource{{PeerDeviceID: "34020000001320000001", ResourceCode: "CAMERA001", Name: "camera-1", MethodList: "GET,POST", ResponseMode: "inline"}}
	})
	item, ok, err := projected.GetMapping(context.Background(), "catalog.CAMERA001")
	if err != nil {
		t.Fatalf("get mapping: %v", err)
	}
	if !ok {
		t.Fatalf("expected remote catalog mapping")
	}
	if item.DeviceID != "34020000001320000001" || item.ResourceCode != "CAMERA001" {
		t.Fatalf("unexpected mapping projection: %+v", item)
	}
	if !item.Enabled || item.TunnelTargetMappingID != "resource.CAMERA001" {
		t.Fatalf("remote catalog mapping should be enabled auto-generated formal mapping: %+v", item)
	}
}

func TestRuntimeProxyMappingRepositoryRefreshesCacheOnRevisionChange(t *testing.T) {
	repo := NewMemoryRuntimeConfigRepository(domain.RuntimeConfig{
		Topology:  domain.Topology{Nodes: []domain.Node{{ID: "peer-1", Role: domain.NodePeer, Enabled: true, DeviceID: "34020000001320000001"}}},
		Resources: []domain.Resource{{ResourceCode: "R1", Name: "resource-1", Enabled: true, TargetURL: "http://198.51.100.10:8080", Methods: []string{"GET"}, ResponseMode: domain.ResponseInline}},
		Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto},
	}, RuntimeConfigMetadata{})
	projected := NewRuntimeProxyMappingRepository(repo)

	if _, ok, err := projected.GetMapping(context.Background(), "resource.R1"); err != nil || !ok {
		t.Fatalf("expected initial mapping, ok=%v err=%v", ok, err)
	}

	_, err := repo.ReplaceRuntimeConfig(context.Background(), domain.RuntimeConfig{
		Topology:  domain.Topology{Nodes: []domain.Node{{ID: "peer-1", Role: domain.NodePeer, Enabled: true, DeviceID: "34020000001320000001"}}},
		Resources: []domain.Resource{{ResourceCode: "R2", Name: "resource-2", Enabled: true, TargetURL: "http://198.51.100.20:8080", Methods: []string{"GET"}, ResponseMode: domain.ResponseInline}},
		Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto},
	}, RuntimeConfigMetadata{Reason: "test-refresh"})
	if err != nil {
		t.Fatalf("ReplaceRuntimeConfig() error = %v", err)
	}

	if _, ok, err := projected.GetMapping(context.Background(), "resource.R1"); err != nil || ok {
		t.Fatalf("stale mapping should disappear after revision refresh, ok=%v err=%v", ok, err)
	}
	item, ok, err := projected.GetMapping(context.Background(), "resource.R2")
	if err != nil {
		t.Fatalf("GetMapping(resource.R2) error = %v", err)
	}
	if !ok {
		t.Fatalf("expected refreshed mapping to be available")
	}
	if item.TargetBaseURL != "http://198.51.100.20:8080" {
		t.Fatalf("unexpected refreshed mapping: %+v", item)
	}

	items, err := projected.ListMappings(context.Background())
	if err != nil {
		t.Fatalf("ListMappings() error = %v", err)
	}
	if len(items) != 1 || items[0].MappingID != "resource.R2" {
		t.Fatalf("unexpected refreshed mapping list: %+v", items)
	}
}
