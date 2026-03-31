package filter

import (
	"fmt"
	"strings"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

type AuthFilter struct {
	token string
	sink  transport.MetricsSink
}

func NewAuthFilter(token string) *AuthFilter { return &AuthFilter{token: token} }
func (f *AuthFilter) Name() string           { return "auth_filter" }

func (f *AuthFilter) Apply(ctx *transport.Context, packet *transport.Packet) error {
	if f.token == "" {
		return nil
	}
	if packet != nil && packet.Direction == transport.DirectionEgress {
		return nil
	}
	if shouldBypassStandardSIPGB28181(packet) {
		return nil
	}
	packet.EnsureInitialized()
	candidates := []string{
		transport.AttrString(packet.Attrs, transport.AttrAuthToken),
		packet.Header("Authorization"),
	}
	for _, v := range candidates {
		if strings.TrimSpace(v) == f.token {
			return nil
		}
	}
	if f.sink != nil {
		f.sink.CountDrop("auth_failed")
	}
	ctx.Abort("invalid auth token")
	return fmt.Errorf("%w: invalid auth token", transport.ErrAbort)
}

func shouldBypassStandardSIPGB28181(packet *transport.Packet) bool {
	if packet == nil {
		return false
	}
	if !looksLikeSIPOrDecodedSIP(packet) {
		return false
	}
	meta, _ := packet.Attrs[transport.AttrGB28181].(gb28181profile.Meta)
	if strings.TrimSpace(meta.TunnelStage) != "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(meta.CmdType), "DeviceControl") || payloadContainsDeviceControl(packet) {
		return false
	}
	messageType := strings.ToLower(firstNonEmpty(
		transport.AttrString(packet.Attrs, transport.AttrMessageType),
		meta.MessageType,
		inferMessageTypeFromSIP(packet),
	))
	if messageType == "response" {
		return true
	}
	method := strings.ToUpper(firstNonEmpty(
		transport.AttrString(packet.Attrs, transport.AttrMethod),
		meta.Method,
		methodFromCSeq(packet.Header("CSeq")),
		inferMethodFromSIP(packet),
	))
	switch method {
	case "REGISTER", "MESSAGE", "SUBSCRIBE", "NOTIFY", "ACK", "INVITE", "BYE", "OPTIONS":
		return true
	default:
		return false
	}
}

func looksLikeSIPOrDecodedSIP(packet *transport.Packet) bool {
	if packet == nil {
		return false
	}
	if packet.Protocol == transport.ProtocolSIP || packet.Codec == transport.CodecSIP {
		return true
	}
	return looksLikeSIPMessage(packet.RawFrame) || looksLikeSIPMessage(packet.Payload)
}

func looksLikeSIPMessage(payload []byte) bool {
	line := strings.ToUpper(strings.TrimSpace(firstLine(payload)))
	if line == "" {
		return false
	}
	return strings.HasPrefix(line, "REGISTER SIP:") ||
		strings.HasPrefix(line, "MESSAGE SIP:") ||
		strings.HasPrefix(line, "SUBSCRIBE SIP:") ||
		strings.HasPrefix(line, "NOTIFY SIP:") ||
		strings.HasPrefix(line, "ACK SIP:") ||
		strings.HasPrefix(line, "INVITE SIP:") ||
		strings.HasPrefix(line, "BYE SIP:") ||
		strings.HasPrefix(line, "OPTIONS SIP:") ||
		strings.HasPrefix(line, "SIP/2.0")
}

func payloadContainsDeviceControl(packet *transport.Packet) bool {
	if packet == nil {
		return false
	}
	payload := strings.ToLower(string(packet.Payload))
	return strings.Contains(payload, "<cmdtype>devicecontrol</cmdtype>") || strings.Contains(payload, "<control>")
}

func inferMessageTypeFromSIP(packet *transport.Packet) string {
	if packet == nil {
		return ""
	}
	line := strings.ToUpper(strings.TrimSpace(firstLine(packet.RawFrame)))
	if line == "" {
		line = strings.ToUpper(strings.TrimSpace(firstLine(packet.Payload)))
	}
	if strings.HasPrefix(line, "SIP/2.0") {
		return "response"
	}
	if strings.Contains(line, " SIP:") {
		return "request"
	}
	return ""
}

func inferMethodFromSIP(packet *transport.Packet) string {
	if packet == nil {
		return ""
	}
	line := strings.TrimSpace(firstLine(packet.RawFrame))
	if line == "" {
		line = strings.TrimSpace(firstLine(packet.Payload))
	}
	if line == "" {
		return ""
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	candidate := strings.ToUpper(strings.TrimSpace(fields[0]))
	switch candidate {
	case "REGISTER", "MESSAGE", "SUBSCRIBE", "NOTIFY", "ACK", "INVITE", "BYE", "OPTIONS":
		return candidate
	default:
		return ""
	}
}

func methodFromCSeq(value string) string {
	parts := strings.Fields(strings.TrimSpace(value))
	if len(parts) < 2 {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(parts[1]))
}

func firstLine(payload []byte) string {
	if len(payload) == 0 {
		return ""
	}
	text := string(payload)
	if idx := strings.IndexAny(text, "\r\n"); idx >= 0 {
		return text[:idx]
	}
	return text
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
