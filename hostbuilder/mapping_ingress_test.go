package hostbuilder

import (
	"testing"

	"httpoversip/gateway/api"
	"httpoversip/gateway/domain"
	"httpoversip/gateway/repository"
)

func TestBuildMappingIngressServersBuildsDedicatedServers(t *testing.T) {
	repo := repository.NewMemoryRuntimeConfigRepository(domain.RuntimeConfig{
		Topology:      domain.Topology{LocalNodeID: "local", Nodes: []domain.Node{{ID: "local", Role: domain.NodeLocal, Enabled: true}}},
		Resources:     []domain.Resource{{ResourceCode: "R1", Enabled: true, Methods: []string{"GET"}, ResponseMode: domain.ResponseAuto}},
		ProxyMappings: []domain.ProxyMappingConfig{{ID: "map1", ResourceCode: "R1", Enabled: true, Methods: []string{"GET"}, ResponseMode: domain.ResponseAuto, Entrypoint: domain.ProxyMappingEntrypoint{Listen: ":8086"}}},
		Transport:     domain.Transport{DefaultResponseMode: domain.ResponseAuto},
	}, repository.RuntimeConfigMetadata{})
	servers, err := buildMappingIngressServers(repo, api.Dependencies{}, nil)
	if err != nil {
		t.Fatalf("build mapping ingress servers: %v", err)
	}
	if len(servers) != 1 {
		t.Fatalf("expected 1 mapping ingress server, got %d", len(servers))
	}
	if servers[0].Addr != ":8086" {
		t.Fatalf("unexpected listen addr: %s", servers[0].Addr)
	}
}
