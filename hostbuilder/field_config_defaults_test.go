package hostbuilder

import (
	"path/filepath"
	"testing"
)

func TestLoadFieldAndReleaseDefaultConfigs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		path          string
		wantListen    string
		wantRemote    string
		wantLocalID   string
		wantDeviceID  string
		wantTargetURL string
		wantPeerID    string
	}{
		{
			name:         "field upstream",
			path:         filepath.Join("..", "configs", "field", "upstream", "bootstrap.json"),
			wantListen:   "38.120.2.92:5060",
			wantRemote:   "38.120.3.138:5060",
			wantLocalID:  "upstream-gateway-31010900002000000001",
			wantDeviceID: "31010900002000000001",
			wantPeerID:   "downstream-gateway-31010900002000000002",
		},
		{
			name:          "field downstream",
			path:          filepath.Join("..", "configs", "field", "downstream", "bootstrap.json"),
			wantListen:    "15.169.35.59:5060",
			wantRemote:    "15.169.35.5:5060",
			wantLocalID:   "downstream-gateway-31010900002000000002",
			wantDeviceID:  "31010900002000000002",
			wantTargetURL: "http://15.169.129.50:8086",
		},
		{
			name:         "release upstream",
			path:         filepath.Join("..", "release_configs", "upstream", "bootstrap.json"),
			wantListen:   "38.120.2.92:5060",
			wantRemote:   "38.120.3.138:5060",
			wantLocalID:  "upstream-gateway-31010900002000000001",
			wantDeviceID: "31010900002000000001",
			wantPeerID:   "downstream-gateway-31010900002000000002",
		},
		{
			name:          "release downstream",
			path:          filepath.Join("..", "release_configs", "downstream", "bootstrap.json"),
			wantListen:    "15.169.35.59:5060",
			wantRemote:    "15.169.35.5:5060",
			wantLocalID:   "downstream-gateway-31010900002000000002",
			wantDeviceID:  "31010900002000000002",
			wantTargetURL: "http://15.169.129.50:8086",
		},
		{
			name:         "runthrough upstream",
			path:         filepath.Join("..", "release_configs", "field_runthrough_one_mapping_one_port", "upstream", "bootstrap.json"),
			wantListen:   "38.120.2.92:5060",
			wantRemote:   "38.120.3.138:5060",
			wantLocalID:  "upstream-gateway-31010900002000000001",
			wantDeviceID: "31010900002000000001",
			wantPeerID:   "downstream-gateway-31010900002000000002",
		},
		{
			name:          "runthrough downstream",
			path:          filepath.Join("..", "release_configs", "field_runthrough_one_mapping_one_port", "downstream", "bootstrap.json"),
			wantListen:    "15.169.35.59:5060",
			wantRemote:    "15.169.35.5:5060",
			wantLocalID:   "downstream-gateway-31010900002000000002",
			wantDeviceID:  "31010900002000000002",
			wantTargetURL: "http://15.169.129.50:8086",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			options, err := LoadOptionsFromPath(tc.path)
			if err != nil {
				t.Fatalf("LoadOptionsFromPath(%s) error = %v", tc.path, err)
			}
			if options.Channel.ListenAddress != tc.wantListen {
				t.Fatalf("listen = %s, want %s", options.Channel.ListenAddress, tc.wantListen)
			}
			if options.Channel.RemoteAddress != tc.wantRemote {
				t.Fatalf("remote = %s, want %s", options.Channel.RemoteAddress, tc.wantRemote)
			}
			if got, want := options.Proxy.RangeFetchChunkBytes, int64(64*1024); got != want {
				t.Fatalf("RangeFetchChunkBytes = %d, want %d", got, want)
			}
			if got, want := options.RuntimeConfig.Transport.DownloadPerTransferWindowBytes, int64(128*1024); got != want {
				t.Fatalf("DownloadPerTransferWindowBytes = %d, want %d", got, want)
			}
			if got, want := options.RuntimeConfig.Transport.DownloadPerDeviceWindowBytes, int64(1024*1024); got != want {
				t.Fatalf("DownloadPerDeviceWindowBytes = %d, want %d", got, want)
			}
			if got, want := options.RuntimeConfig.Transport.PlaybackPerTransferWindowBytes, int64(96*1024); got != want {
				t.Fatalf("PlaybackPerTransferWindowBytes = %d, want %d", got, want)
			}
			var localFound bool
			for _, node := range options.RuntimeConfig.Topology.Nodes {
				if node.ID != options.RuntimeConfig.Topology.LocalNodeID {
					continue
				}
				localFound = true
				if node.ID != tc.wantLocalID {
					t.Fatalf("local node id = %s, want %s", node.ID, tc.wantLocalID)
				}
				if node.DeviceID != tc.wantDeviceID {
					t.Fatalf("local device id = %s, want %s", node.DeviceID, tc.wantDeviceID)
				}
				if node.MediaPortStart != 20000 || node.MediaPortEnd != 20999 {
					t.Fatalf("local media port range = %d-%d, want 20000-20999", node.MediaPortStart, node.MediaPortEnd)
				}
				if node.HTTPPortStart != 8000 || node.HTTPPortEnd != 9000 {
					t.Fatalf("local http port range = %d-%d, want 8000-9000", node.HTTPPortStart, node.HTTPPortEnd)
				}
			}
			if !localFound {
				t.Fatalf("local node %s not found", options.RuntimeConfig.Topology.LocalNodeID)
			}
			if tc.wantPeerID != "" {
				if len(options.RuntimeConfig.ProxyMappings) != 1 {
					t.Fatalf("proxy mappings len = %d, want 1", len(options.RuntimeConfig.ProxyMappings))
				}
				mapping := options.RuntimeConfig.ProxyMappings[0]
				if mapping.PeerNodeID != tc.wantPeerID {
					t.Fatalf("peer_node_id = %s, want %s", mapping.PeerNodeID, tc.wantPeerID)
				}
				if mapping.IngressListen() != ":8086" {
					t.Fatalf("entrypoint listen = %s, want :8086", mapping.IngressListen())
				}
			}
			if tc.wantTargetURL != "" {
				if len(options.RuntimeConfig.Resources) != 1 {
					t.Fatalf("resources len = %d, want 1", len(options.RuntimeConfig.Resources))
				}
				if options.RuntimeConfig.Resources[0].TargetURL != tc.wantTargetURL {
					t.Fatalf("resource target = %s, want %s", options.RuntimeConfig.Resources[0].TargetURL, tc.wantTargetURL)
				}
			}
		})
	}
}
