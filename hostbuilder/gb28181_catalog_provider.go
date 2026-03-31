package hostbuilder

import (
	"context"
	"strconv"
	"strings"

	"httpoversip/gateway/domain"
	"httpoversip/gateway/repository"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func configureGB28181ServiceFromRuntime(svc *gb28181service.Service, repo repository.RuntimeConfigRepository) {
	if svc == nil || repo == nil {
		return
	}
	ctx := context.Background()
	topology, err := repo.GetTopology(ctx)
	if err == nil {
		for _, node := range topology.Nodes {
			if !node.Enabled {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(node.ID), strings.TrimSpace(topology.LocalNodeID)) || node.Role == domain.NodeLocal {
				svc.SetLocalNode(gb28181service.LocalNode{NodeID: strings.TrimSpace(node.ID), DeviceID: firstNonEmptyStringHB(strings.TrimSpace(node.DeviceID), strings.TrimSpace(node.ID)), SIPIP: strings.TrimSpace(node.SIPIP), SIPPort: node.SIPPort, Transport: firstNonEmptyStringHB(strings.TrimSpace(node.Transport), "udp"), ContactHost: firstNonEmptyStringHB(strings.TrimSpace(node.SIPIP), strings.TrimSpace(node.ID)), ContactPort: node.SIPPort, DisplayName: strings.TrimSpace(node.Name), PreferredTag: strings.TrimSpace(node.ID), RegisterAuthRealm: strings.TrimSpace(node.RegisterAuthRealm)})
				continue
			}
			svc.UpsertConfiguredPeer(gb28181service.ConfiguredPeer{NodeID: strings.TrimSpace(node.ID), DeviceID: firstNonEmptyStringHB(strings.TrimSpace(node.DeviceID), strings.TrimSpace(node.ID)), RemoteAddr: buildNodeSIPAddr(node), CallbackAddr: buildNodeSIPAddr(node), Transport: firstNonEmptyStringHB(strings.TrimSpace(node.Transport), "udp"), RegisterAuthUsername: strings.TrimSpace(node.RegisterAuthUsername), RegisterAuthPassword: strings.TrimSpace(node.RegisterAuthPassword), RegisterAuthRealm: strings.TrimSpace(node.RegisterAuthRealm), Description: strings.TrimSpace(node.Name)})
		}
	}
	svc.ConfigureCatalogProvider(func() []gb28181profile.CatalogDevice {
		resources, err := repo.ListResources(ctx)
		if err != nil {
			return nil
		}
		items := make([]gb28181profile.CatalogDevice, 0, len(resources))
		for _, resource := range resources {
			resource.Normalize()
			if !resource.Enabled || !resource.ShouldPublishCatalog() {
				continue
			}
			items = append(items, gb28181profile.CatalogDevice{DeviceID: strings.TrimSpace(resource.ResourceCode), Name: firstNonEmptyStringHB(strings.TrimSpace(resource.Name), strings.TrimSpace(resource.ResourceCode)), Status: "ON", MethodList: strings.Join(resource.Methods, ","), ResponseMode: string(resource.ResponseMode), SupportsRequestFragmentation: true, SupportsRequestBodyEncodingGzip: true})
		}
		return items
	})
}

func buildNodeSIPAddr(node domain.Node) string {
	host := strings.TrimSpace(node.SIPIP)
	if host == "" || node.SIPPort <= 0 {
		return ""
	}
	return host + ":" + itoaHB(node.SIPPort)
}

func itoaHB(value int) string { return strconv.Itoa(value) }

func firstNonEmptyStringHB(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
