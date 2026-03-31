package codecsip

import (
	"fmt"
	"strings"

	transportcodec "httpoversip/transport/codec"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	sipprofile "httpoversip/transport/codec-sip/profile"
)

type Codec struct{ profiles *sipprofile.Registry }

func NewCodec() *Codec {
	profiles := sipprofile.NewRegistry()
	_ = profiles.Register(gb28181profile.NewProfile())
	return &Codec{profiles: profiles}
}
func (c *Codec) Name() string      { return "codec-sip" }
func (c *Codec) Aliases() []string { return []string{"sip"} }
func (c *Codec) ContentTypes() []string {
	return []string{"application/sdp", "application/xml", "application/manscdp+xml"}
}
func (c *Codec) Decode(raw []byte) (*transportcodec.Envelope, error) {
	msg, err := Decode(raw)
	if err != nil {
		return nil, err
	}
	contentType := msg.Headers.Get("Content-Type")
	env := &transportcodec.Envelope{Protocol: "sip", Codec: c.Name(), ContentType: contentType, Header: headerToMap(msg.Headers), Payload: append([]byte{}, msg.Body...), Meta: map[string]any{"start_line": msg.StartLineText()}}
	if msg.Line.IsRequest {
		env.Meta["message_type"] = "request"
		env.Meta["method"] = msg.Line.Method
		env.Meta["request_uri"] = msg.Line.RequestURI
	} else {
		env.Meta["message_type"] = "response"
		env.Meta["status_code"] = msg.Line.StatusCode
		env.Meta["reason"] = msg.Line.Reason
	}
	if equalFold(msg.Headers.Get("X-HOS-Reliable"), "true") {
		env.Meta["reliable"] = true
	}
	if value := strings.TrimSpace(msg.Headers.Get("X-HOS-Request-ID")); value != "" {
		env.Meta["request_id"] = value
	}
	if value := strings.TrimSpace(msg.Headers.Get("X-HOS-Session-ID")); value != "" {
		env.Meta["session_id"] = value
	}
	if value := strings.TrimSpace(msg.Headers.Get("X-HOS-Mapping-ID")); value != "" {
		env.Meta["mapping_id"] = value
	}
	view := newMessageView(msg)
	for _, p := range c.profiles.Match(view) {
		if err := p.DecodeMeta(view, env); err != nil {
			return nil, err
		}
		break
	}
	return env, nil
}
func (c *Codec) Encode(env *transportcodec.Envelope) ([]byte, error) {
	if env == nil {
		return nil, fmt.Errorf("nil sip envelope")
	}
	if err := c.applyProfileEncode(env); err != nil {
		return nil, err
	}
	msg := &Message{Headers: mapToHeader(env.Header), Body: append([]byte{}, env.Payload...)}
	if env.ContentType != "" && msg.Headers.Get("Content-Type") == "" {
		msg.Headers.Set("Content-Type", env.ContentType)
	}
	if line, ok := env.Meta["start_line"].(string); ok && strings.TrimSpace(line) != "" {
		parsed, err := ParseStartLine(line)
		if err == nil {
			msg.Line = parsed
		} else {
			msg.Line.Raw = strings.TrimSpace(line)
		}
	}
	if reliable, ok := env.Meta["reliable"].(bool); ok && reliable {
		msg.Headers.Set("X-HOS-Reliable", "true")
	}
	if value := stringValue(env.Meta["request_id"]); value != "" {
		msg.Headers.Set("X-HOS-Request-ID", value)
	}
	if value := stringValue(env.Meta["session_id"]); value != "" {
		msg.Headers.Set("X-HOS-Session-ID", value)
	}
	if value := stringValue(env.Meta["mapping_id"]); value != "" {
		msg.Headers.Set("X-HOS-Mapping-ID", value)
	}
	if msg.Line.Raw == "" && msg.Line.Method == "" && msg.Line.StatusCode == 0 {
		if strings.EqualFold(stringValue(env.Meta["message_type"]), "response") || env.Meta["status_code"] != nil {
			msg.Line = StartLine{Version: "SIP/2.0", StatusCode: intValue(env.Meta["status_code"], 200), Reason: stringValue(env.Meta["reason"])}
		} else {
			msg.Line = StartLine{IsRequest: true, Method: fallbackString(stringValue(env.Meta["method"]), "MESSAGE"), RequestURI: fallbackString(stringValue(env.Meta["request_uri"]), "sip:unknown@invalid"), Version: "SIP/2.0"}
		}
	}
	return Encode(msg), nil
}
func (c *Codec) applyProfileEncode(env *transportcodec.Envelope) error {
	if c == nil || c.profiles == nil || env == nil {
		return nil
	}
	profileName := strings.TrimSpace(env.Profile)
	if profileName == "" {
		profileName = stringValue(env.Meta["profile"])
	}
	if profileName == "" {
		return nil
	}
	p, ok := c.profiles.Lookup(profileName)
	if !ok {
		return fmt.Errorf("unsupported sip profile %q", profileName)
	}
	return p.Encode(env)
}
func headerToMap(h Header) map[string][]string {
	out := map[string][]string{}
	for k, values := range h {
		copied := make([]string, len(values))
		copy(copied, values)
		out[k] = copied
	}
	return out
}
func mapToHeader(in map[string][]string) Header {
	out := Header{}
	for k, values := range in {
		copied := make([]string, len(values))
		copy(copied, values)
		out[k] = copied
	}
	return out
}
func stringValue(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }
func intValue(v any, fallback int) int {
	switch n := v.(type) {
	case int:
		return n
	case int32:
		return int(n)
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return fallback
	}
}
func fallbackString(v string, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

type messageView struct{ msg *Message }

func newMessageView(msg *Message) messageView { return messageView{msg: msg} }
func (v messageView) StartLine() string {
	if v.msg == nil {
		return ""
	}
	return v.msg.StartLineText()
}
func (v messageView) Header(name string) string {
	if v.msg == nil {
		return ""
	}
	return v.msg.Headers.Get(name)
}
func (v messageView) Headers() map[string][]string {
	if v.msg == nil {
		return nil
	}
	return headerToMap(v.msg.Headers)
}
func (v messageView) BodyBytes() []byte {
	if v.msg == nil {
		return nil
	}
	return append([]byte{}, v.msg.Body...)
}
func (v messageView) IsRequest() bool { return v.msg != nil && v.msg.Line.IsRequest }
func (v messageView) Method() string {
	if v.msg == nil {
		return ""
	}
	return v.msg.Line.Method
}
func (v messageView) RequestURI() string {
	if v.msg == nil {
		return ""
	}
	return v.msg.Line.RequestURI
}
func (v messageView) StatusCode() int {
	if v.msg == nil {
		return 0
	}
	return v.msg.Line.StatusCode
}
func (v messageView) Reason() string {
	if v.msg == nil {
		return ""
	}
	return v.msg.Line.Reason
}
