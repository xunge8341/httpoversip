package domain

import "testing"

func TestValidateRuntimeConfigRejectsDuplicateProxyMappingEntrypointListen(t *testing.T) {
	cfg := RuntimeConfig{
		Topology:  Topology{LocalNodeID: "local", Nodes: []Node{{ID: "local", Role: NodeLocal, Enabled: true}}},
		Resources: []Resource{{ResourceCode: "R1", Enabled: true, TargetURL: "http://198.51.100.10:8080", Methods: []string{"GET"}, ResponseMode: ResponseAuto}},
		ProxyMappings: []ProxyMappingConfig{
			{ID: "map1", Enabled: true, PeerNodeID: "local", ResourceCode: "R1", Methods: []string{"GET"}, ResponseMode: ResponseAuto, Entrypoint: ProxyMappingEntrypoint{Listen: ":8086"}},
			{ID: "map2", Enabled: true, PeerNodeID: "local", ResourceCode: "R1", Methods: []string{"GET"}, ResponseMode: ResponseAuto, Entrypoint: ProxyMappingEntrypoint{Listen: ":8086"}},
		},
		Transport: Transport{DefaultResponseMode: ResponseAuto},
	}
	if err := ValidateRuntimeConfig(cfg); err == nil {
		t.Fatalf("expected duplicate entrypoint.listen validation error")
	}
}
