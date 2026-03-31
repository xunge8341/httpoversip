package gb28181

import (
	"fmt"
	"strings"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func (s *Service) BuildRegisterPacket(peer ConfiguredPeer, expires time.Duration) (*transport.Packet, error) {
	if s == nil {
		return nil, fmt.Errorf("nil gb28181 service")
	}
	local := s.LocalNode()
	localUser := firstNonEmptyString(strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID), "gateway")
	registrarURI := buildRegistrarRequestURI(peer)
	registrarAOR := buildRegistrarAOR(peer, localUser)
	callID := fmt.Sprintf("register-%d", time.Now().UTC().UnixNano())
	packet, err := transport.BuildSIPRequestPacket(transport.SIPRequestMessage{Method: "REGISTER", RequestURI: registrarURI, From: ensureTaggedURI(registrarAOR, firstNonEmptyString(local.PreferredTag, "reg")), To: registrarAOR, Contact: localContactURI(local, localUser), CallID: callID, CSeq: "1 REGISTER", Transport: firstNonEmptyString(peer.Transport, local.Transport, "udp"), LocalAddr: buildLocalAddr(local), PeerAddr: firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr), Profile: transport.ProfileGB28181})
	if err != nil {
		return nil, err
	}
	if expires <= 0 {
		expires = s.cfg.RegisterExpires
	}
	packet.Headers["Date"] = []string{time.Now().UTC().Format(time.RFC1123)}
	packet.Headers["Expires"] = []string{itoa(int(expires / time.Second))}
	packet.Headers["Allow"] = []string{"REGISTER, MESSAGE, SUBSCRIBE, NOTIFY, INVITE, ACK, BYE"}
	packet.Headers["Server"] = []string{serverHeader(local)}
	packet.Attrs[transport.AttrGB28181] = gb28181profile.Meta{MessageType: "request", Method: "REGISTER", RequestURI: registrarURI, DeviceID: strings.TrimSpace(local.DeviceID)}
	return packet, nil
}

func (s *Service) BuildKeepalivePacket(peer ConfiguredPeer) (*transport.Packet, error) {
	if s == nil {
		return nil, fmt.Errorf("nil gb28181 service")
	}
	local := s.LocalNode()
	body := gb28181profile.BuildKeepalive(firstNonEmptyString(strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID)), 1, "OK")
	requestURI := buildConfiguredPeerRequestURI(peer)
	callID := fmt.Sprintf("keepalive-%d", time.Now().UTC().UnixNano())
	packet, err := transport.BuildSIPRequestPacket(transport.SIPRequestMessage{Method: "MESSAGE", RequestURI: requestURI, From: fmt.Sprintf("<sip:%s@%s>;tag=%s", firstNonEmptyString(strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID), "gateway"), hostPart(firstNonEmptyString(local.ContactHost, local.SIPIP, local.NodeID)), firstNonEmptyString(local.PreferredTag, "keepalive")), To: fmt.Sprintf("<%s>", requestURI), Contact: localContactURI(local, firstNonEmptyString(strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID), "gateway")), CallID: callID, CSeq: "1 MESSAGE", Transport: firstNonEmptyString(peer.Transport, local.Transport, "udp"), LocalAddr: buildLocalAddr(local), PeerAddr: firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr), Profile: transport.ProfileGB28181, ContentType: gb28181profile.ContentType, Body: body})
	if err != nil {
		return nil, err
	}
	packet.Headers["Date"] = []string{time.Now().UTC().Format(time.RFC1123)}
	packet.Headers["Server"] = []string{serverHeader(local)}
	packet.Attrs[transport.AttrGB28181] = gb28181profile.Meta{MessageType: "request", Method: "MESSAGE", RequestURI: requestURI, CmdType: "Keepalive", DeviceID: strings.TrimSpace(local.DeviceID)}
	return packet, nil
}

func (s *Service) BuildCatalogSubscribePacket(peer PeerState, expires time.Duration) (*transport.Packet, error) {
	if s == nil {
		return nil, fmt.Errorf("nil gb28181 service")
	}
	local := s.LocalNode()
	localUser := firstNonEmptyString(strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID), "gateway")
	deviceID := strings.TrimSpace(peer.DeviceID)
	requestURI := buildRequestURI(deviceID, peer)
	callID := fmt.Sprintf("catalog-subscribe-%d", time.Now().UTC().UnixNano())
	eventValue := catalogEventHeader(deviceID)
	packet, err := transport.BuildSIPRequestPacket(transport.SIPRequestMessage{Method: "SUBSCRIBE", RequestURI: requestURI, From: ensureTaggedURI(fmt.Sprintf("<sip:%s@%s>", localUser, hostPart(firstNonEmptyString(local.ContactHost, local.SIPIP, local.NodeID))), firstNonEmptyString(local.PreferredTag, "sub")), To: fmt.Sprintf("<sip:%s@%s>", deviceID, hostPart(firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr, deviceID))), Contact: localContactURI(local, localUser), CallID: callID, CSeq: "1 SUBSCRIBE", Transport: firstNonEmptyString(peer.Transport, local.Transport, "udp"), LocalAddr: peer.LocalTransportAddr(), PeerAddr: firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr), Profile: transport.ProfileGB28181, ContentType: gb28181profile.ContentType, Body: gb28181profile.BuildCatalogQuery(localUser, 1)})
	if err != nil {
		return nil, err
	}
	if expires <= 0 {
		expires = s.cfg.SubscriptionTTL
	}
	packet.Headers["Date"] = []string{time.Now().UTC().Format(time.RFC1123)}
	packet.Headers["Event"] = []string{eventValue}
	packet.Headers["Expires"] = []string{itoa(int(expires / time.Second))}
	packet.Headers["Accept"] = []string{gb28181profile.ContentType}
	packet.Headers["Allow-Events"] = []string{"Catalog"}
	packet.Headers["Server"] = []string{serverHeader(local)}
	packet.Attrs[transport.AttrGB28181] = gb28181profile.Meta{MessageType: "request", Method: "SUBSCRIBE", RequestURI: requestURI, CmdType: "Catalog", DeviceID: deviceID}
	return packet, nil
}

func (s *Service) BuildCatalogNotifyPackets(peer PeerState, devices []gb28181profile.CatalogDevice) ([]*transport.Packet, error) {
	if s == nil {
		return nil, fmt.Errorf("nil gb28181 service")
	}
	local := s.LocalNode()
	localUser := firstNonEmptyString(strings.TrimSpace(local.DeviceID), strings.TrimSpace(local.NodeID), "gateway")
	chunks, err := chunkCatalogDevicesByBudget(s, localUser, devices, 1200)
	if err != nil {
		return nil, err
	}
	packets := make([]*transport.Packet, 0, len(chunks))
	for idx, chunk := range chunks {
		body, err := s.BuildCatalogNotify(localUser, idx+1, chunk)
		if err != nil {
			return nil, err
		}
		requestURI := firstNonEmptyString(strings.TrimSpace(peer.SubscribeDialog.RemoteTarget), buildRequestURI(peer.DeviceID, peer))
		fromURI := ensureTaggedURI(firstNonEmptyString(peer.SubscribeDialog.LocalURI, fmt.Sprintf("<sip:%s@%s>", localUser, hostPart(firstNonEmptyString(local.ContactHost, local.SIPIP, local.NodeID)))), firstNonEmptyString(peer.SubscribeDialog.LocalTag, local.PreferredTag, "notify"))
		toURI := ensureTaggedURI(firstNonEmptyString(peer.SubscribeDialog.RemoteURI, fmt.Sprintf("<sip:%s@%s>", peer.DeviceID, hostPart(firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr, peer.DeviceID)))), peer.SubscribeDialog.RemoteTag)
		packet, err := transport.BuildSIPRequestPacket(transport.SIPRequestMessage{Method: "NOTIFY", RequestURI: requestURI, From: fromURI, To: toURI, Contact: localContactURI(local, localUser), CallID: firstNonEmptyString(peer.SubscribeDialog.CallID, fmt.Sprintf("notify-%d", time.Now().UTC().UnixNano())), CSeq: fmt.Sprintf("%d NOTIFY", idx+1), Transport: firstNonEmptyString(peer.Transport, local.Transport, "udp"), LocalAddr: peer.LocalTransportAddr(), PeerAddr: firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr), Profile: transport.ProfileGB28181, ContentType: gb28181profile.ContentType, Body: body})
		if err != nil {
			return nil, err
		}
		expires := int(s.cfg.SubscriptionTTL / time.Second)
		if !peer.SubscriptionExpiresAt.IsZero() {
			remaining := int(time.Until(peer.SubscriptionExpiresAt).Seconds())
			if remaining > 0 {
				expires = remaining
			}
		}
		packet.Headers["Date"] = []string{time.Now().UTC().Format(time.RFC1123)}
		packet.Headers["Event"] = []string{catalogEventHeader(peer.DeviceID)}
		packet.Headers["Allow-Events"] = []string{"Catalog"}
		packet.Headers["Subscription-State"] = []string{fmt.Sprintf("active;expires=%d", expires)}
		packet.Headers["Server"] = []string{serverHeader(local)}
		packet.Attrs[transport.AttrGB28181] = gb28181profile.Meta{MessageType: "request", Method: "NOTIFY", RequestURI: requestURI, CmdType: "Catalog", DeviceID: peer.DeviceID}
		packets = append(packets, packet)
	}
	return packets, nil
}

func (s *Service) BuildACKPacket(invite PendingInvite, response *transport.Packet) (*transport.Packet, error) {
	if s == nil {
		return nil, fmt.Errorf("nil gb28181 service")
	}
	peerAddr := ""
	if response != nil {
		peerAddr = firstNonEmptyString(response.PeerAddr, response.LocalAddr)
	}
	packet, err := transport.BuildSIPRequestPacket(transport.SIPRequestMessage{Method: "ACK", RequestURI: firstNonEmptyString(invite.RemoteTarget, strings.Trim(invite.RemoteURI, "<>")), From: firstNonEmptyString(invite.LocalURI, "<sip:gateway@localhost>;tag=ack"), To: firstNonEmptyString(invite.RemoteURI, "<sip:peer@localhost>"), Contact: invite.ContactURI, CallID: invite.CallID, CSeq: fmt.Sprintf("%d ACK", invite.CSeq), Transport: firstNonEmptyString(invite.Transport, "udp"), PeerAddr: peerAddr, Profile: transport.ProfileGB28181})
	if err != nil {
		return nil, err
	}
	packet.Headers["Date"] = []string{time.Now().UTC().Format(time.RFC1123)}
	packet.Attrs[transport.AttrGB28181] = gb28181profile.Meta{MessageType: "request", Method: "ACK", RequestURI: firstNonEmptyString(invite.RemoteTarget, strings.Trim(invite.RemoteURI, "<>")), DeviceID: invite.DeviceID}
	return packet, nil
}

func localContactURI(local LocalNode, user string) string {
	host := hostPart(firstNonEmptyString(local.ContactHost, local.SIPIP, local.NodeID))
	port := local.ContactPort
	if port <= 0 {
		port = local.SIPPort
	}
	return fmt.Sprintf("<sip:%s@%s:%d>", user, host, maxIntGB(port, 0))
}

func chunkCatalogDevicesByBudget(s *Service, deviceID string, items []gb28181profile.CatalogDevice, budget int) ([][]gb28181profile.CatalogDevice, error) {
	if len(items) == 0 {
		return nil, nil
	}
	if budget <= 256 {
		budget = 1200
	}
	var out [][]gb28181profile.CatalogDevice
	current := make([]gb28181profile.CatalogDevice, 0, len(items))
	for _, item := range items {
		trial := append(append([]gb28181profile.CatalogDevice(nil), current...), item)
		body, err := s.BuildCatalogNotify(deviceID, len(out)+1, trial)
		if err != nil {
			return nil, err
		}
		if len(current) > 0 && len(body) > budget {
			out = append(out, append([]gb28181profile.CatalogDevice(nil), current...))
			current = []gb28181profile.CatalogDevice{item}
			continue
		}
		current = trial
	}
	if len(current) > 0 {
		out = append(out, append([]gb28181profile.CatalogDevice(nil), current...))
	}
	return out, nil
}

func buildConfiguredPeerRequestURI(peer ConfiguredPeer) string {
	return fmt.Sprintf("sip:%s@%s", firstNonEmptyString(strings.TrimSpace(peer.DeviceID), strings.TrimSpace(peer.NodeID), "peer"), hostPart(firstNonEmptyString(peer.RemoteAddr, peer.CallbackAddr, peer.DeviceID, peer.NodeID)))
}
func buildRegistrarRequestURI(peer ConfiguredPeer) string {
	return fmt.Sprintf("sip:%s", configuredPeerAuthority(peer))
}
func buildRegistrarAOR(peer ConfiguredPeer, user string) string {
	return fmt.Sprintf("<sip:%s@%s>", user, configuredPeerAuthority(peer))
}
func configuredPeerAuthority(peer ConfiguredPeer) string {
	if authority, ok := extractAuthority(firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr)); ok {
		return authority
	}
	return hostPart(firstNonEmptyString(peer.CallbackAddr, peer.RemoteAddr, peer.DeviceID, peer.NodeID))
}
func extractAuthority(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if strings.Contains(trimmed, "@") {
		trimmed = strings.SplitN(trimmed, "@", 2)[1]
	}
	trimmed = strings.Trim(trimmed, "<>")
	if idx := strings.Index(trimmed, ";"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if trimmed == "" {
		return "", false
	}
	return trimmed, true
}
func ensureTaggedURI(raw string, tag string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(strings.ToLower(trimmed), ";tag=") || strings.TrimSpace(tag) == "" {
		return trimmed
	}
	return trimmed + ";tag=" + strings.TrimSpace(tag)
}
func catalogEventHeader(deviceID string) string {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return "Catalog"
	}
	return fmt.Sprintf("Catalog;id=%s", deviceID)
}
func serverHeader(local LocalNode) string {
	return firstNonEmptyString(strings.TrimSpace(local.ServerHeader), "httpoversip-gb28181")
}
func buildLocalAddr(local LocalNode) string {
	host := strings.TrimSpace(firstNonEmptyString(local.SIPIP, local.ContactHost))
	if host == "" {
		return ""
	}
	if local.SIPPort > 0 {
		return fmt.Sprintf("%s:%d", host, local.SIPPort)
	}
	return host
}
func maxIntGB(values ...int) int {
	max := 0
	for _, v := range values {
		if v > max {
			max = v
		}
	}
	return max
}
