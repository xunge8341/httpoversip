package transport

import (
	"fmt"
	"strings"
	"time"
)

func BuildSIPResponsePacket(request *Packet, statusCode int, reason string) (*Packet, error) {
	if request == nil {
		return nil, fmt.Errorf("nil request packet")
	}
	if request.Protocol != ProtocolSIP {
		return nil, fmt.Errorf("packet protocol %q is not sip", request.Protocol)
	}
	response := &Packet{TraceID: request.TraceID, SessionID: request.SessionID, ResourceCode: request.ResourceCode, MappingID: request.MappingID, ChannelID: request.ChannelID, PeerAddr: request.PeerAddr, LocalAddr: request.LocalAddr, Transport: request.Transport, Protocol: ProtocolSIP, Codec: CodecSIP, Profile: request.Profile, Direction: DirectionEgress, Headers: map[string][]string{}, Attrs: CloneAttrs(request.Attrs)}
	response.EnsureInitialized()
	copySIPResponseHeader(response.Headers, request.Headers, "Via")
	copySIPResponseHeader(response.Headers, request.Headers, "From")
	copySIPResponseHeader(response.Headers, request.Headers, "To")
	copySIPResponseHeader(response.Headers, request.Headers, "Call-ID")
	copySIPResponseHeader(response.Headers, request.Headers, "CSeq")
	if values := response.Headers["To"]; len(values) > 0 && !strings.Contains(strings.ToLower(strings.TrimSpace(values[0])), ";tag=") {
		response.Headers["To"] = []string{strings.TrimSpace(values[0]) + fmt.Sprintf(";tag=resp-%d", time.Now().UTC().UnixNano())}
	}
	response.Attrs[AttrMessageType] = "response"
	response.Attrs[AttrStatusCode] = statusCode
	response.Attrs[AttrReason] = firstNonEmptyString(strings.TrimSpace(reason), "OK")
	response.Attrs[AttrStartLine] = fmt.Sprintf("SIP/2.0 %d %s", statusCode, firstNonEmptyString(strings.TrimSpace(reason), "OK"))
	return response, nil
}

func BuildSIPRequestPacket(message SIPRequestMessage) (*Packet, error) {
	if strings.TrimSpace(message.Method) == "" {
		return nil, fmt.Errorf("sip request method is empty")
	}
	if strings.TrimSpace(message.RequestURI) == "" {
		return nil, fmt.Errorf("sip request uri is empty")
	}
	packet := &Packet{TraceID: message.TraceID, SessionID: firstNonEmptyString(strings.TrimSpace(message.CallID), strings.TrimSpace(message.SessionID)), ResourceCode: message.ResourceCode, MappingID: message.MappingID, PeerAddr: message.PeerAddr, LocalAddr: message.LocalAddr, Transport: firstNonEmptyString(strings.TrimSpace(message.Transport), "udp"), Protocol: ProtocolSIP, Codec: CodecSIP, Profile: message.Profile, Direction: DirectionEgress, ContentType: message.ContentType, Headers: map[string][]string{}, Payload: append([]byte{}, message.Body...), Attrs: map[string]any{}}
	packet.EnsureInitialized()
	packet.Attrs[AttrMessageType] = "request"
	packet.Attrs[AttrMethod] = strings.TrimSpace(message.Method)
	packet.Attrs[AttrRequestURI] = strings.TrimSpace(message.RequestURI)
	packet.Attrs[AttrStartLine] = fmt.Sprintf("%s %s SIP/2.0", strings.TrimSpace(message.Method), strings.TrimSpace(message.RequestURI))
	copyHeader(packet.Headers, "Via", defaultViaHeader(message))
	copyHeader(packet.Headers, "From", firstNonEmptyString(strings.TrimSpace(message.From), "<sip:gateway@localhost>;tag=local"))
	copyHeader(packet.Headers, "To", firstNonEmptyString(strings.TrimSpace(message.To), fmt.Sprintf("<%s>", strings.TrimSpace(message.RequestURI))))
	copyHeader(packet.Headers, "Call-ID", firstNonEmptyString(strings.TrimSpace(message.CallID), fmt.Sprintf("call-%d", time.Now().UnixNano())))
	copyHeader(packet.Headers, "CSeq", firstNonEmptyString(strings.TrimSpace(message.CSeq), fmt.Sprintf("1 %s", strings.TrimSpace(message.Method))))
	copyHeader(packet.Headers, "Max-Forwards", "70")
	if strings.TrimSpace(message.Contact) != "" {
		copyHeader(packet.Headers, "Contact", strings.TrimSpace(message.Contact))
	}
	if strings.TrimSpace(message.ContentType) != "" {
		copyHeader(packet.Headers, "Content-Type", strings.TrimSpace(message.ContentType))
	}
	return packet, nil
}

type SIPRequestMessage struct {
	Method       string
	RequestURI   string
	From         string
	To           string
	Contact      string
	CallID       string
	CSeq         string
	Transport    string
	LocalAddr    string
	PeerAddr     string
	Profile      ProfileName
	ContentType  string
	Body         []byte
	TraceID      string
	SessionID    string
	ResourceCode string
	MappingID    string
}

func copySIPResponseHeader(dst map[string][]string, src map[string][]string, key string) {
	if dst == nil || src == nil {
		return
	}
	for name, values := range src {
		if !strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(key)) {
			continue
		}
		copied := make([]string, len(values))
		copy(copied, values)
		dst[name] = copied
		return
	}
}
func copyHeader(headers map[string][]string, key string, value string) {
	if headers == nil || strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
		return
	}
	headers[key] = []string{strings.TrimSpace(value)}
}
func defaultViaHeader(message SIPRequestMessage) string {
	if strings.TrimSpace(message.LocalAddr) != "" {
		return fmt.Sprintf("SIP/2.0/%s %s;branch=z9hG4bK-%d", strings.ToUpper(firstNonEmptyString(strings.TrimSpace(message.Transport), "udp")), strings.TrimSpace(message.LocalAddr), time.Now().UTC().UnixNano())
	}
	return fmt.Sprintf("SIP/2.0/%s gateway.local;branch=z9hG4bK-%d", strings.ToUpper(firstNonEmptyString(strings.TrimSpace(message.Transport), "udp")), time.Now().UTC().UnixNano())
}
func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
