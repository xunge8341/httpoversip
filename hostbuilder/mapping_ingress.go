package hostbuilder

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"httpoversip/gateway/api"
	"httpoversip/gateway/repository"
)

func buildMappingIngressServers(runtimeRepo repository.RuntimeConfigRepository, deps api.Dependencies, logger *slog.Logger) ([]*http.Server, error) {
	if runtimeRepo == nil {
		return nil, nil
	}
	items, err := runtimeRepo.ListProxyMappings(context.Background())
	if err != nil {
		return nil, fmt.Errorf("list proxy mappings for mapping ingress: %w", err)
	}
	servers := make([]*http.Server, 0, len(items))
	seen := map[string]string{}
	for _, item := range items {
		item.Normalize()
		if !item.Enabled || !item.HasEntrypoint() {
			continue
		}
		listen := item.IngressListen()
		if existing, ok := seen[listen]; ok {
			return nil, fmt.Errorf("mapping ingress listen %s is already bound by %s and cannot also bind %s", listen, existing, item.ID)
		}
		seen[listen] = item.ID
		servers = append(servers, api.NewMappingIngressServer(listen, item.ID, deps))
		if logger != nil {
			logger.Info("mapping ingress planned", "mapping_id", item.ID, "listen", listen)
		}
	}
	sort.Slice(servers, func(i, j int) bool { return strings.Compare(servers[i].Addr, servers[j].Addr) < 0 })
	return servers, nil
}
