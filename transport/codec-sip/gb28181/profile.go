package gb28181

import (
	"bytes"
	"strings"
	"unicode"

	transportcodec "httpoversip/transport/codec"
	sipprofile "httpoversip/transport/codec-sip/profile"
)

type Profile struct{}

func NewProfile() *Profile      { return &Profile{} }
func (p *Profile) Name() string { return "gb28181" }

func (p *Profile) Match(view sipprofile.MessageView) bool {
	if view == nil {
		return false
	}
	contentType := strings.ToLower(strings.TrimSpace(view.Header("Content-Type")))
	subject := strings.TrimSpace(view.Header("Subject"))
	body := bytes.ToLower(view.BodyBytes())
	if strings.Contains(contentType, "manscdp+xml") || strings.Contains(contentType, "application/xml") {
		return true
	}
	if subject != "" && strings.Count(subject, ":") == 1 {
		return true
	}
	if bytes.Contains(body, []byte("<cmdtype>")) || bytes.Contains(body, []byte("<query")) || bytes.Contains(body, []byte("<notify")) || bytes.Contains(body, []byte("<control")) {
		return true
	}
	if looksLikeStandardGB28181Signaling(view) {
		return true
	}
	return false
}

func (p *Profile) DecodeMeta(view sipprofile.MessageView, env *transportcodec.Envelope) error {
	if view == nil || env == nil {
		return nil
	}
	if env.Meta == nil {
		env.Meta = map[string]any{}
	}
	meta := ExtractMeta(view)
	env.Profile = p.Name()
	env.Meta["profile"] = p.Name()
	env.Meta["gb28181"] = meta
	if env.ContentType == "" {
		env.ContentType = strings.TrimSpace(view.Header("Content-Type"))
	}
	return nil
}

func (p *Profile) Encode(env *transportcodec.Envelope) error {
	if env == nil {
		return nil
	}
	if env.Meta == nil {
		env.Meta = map[string]any{}
	}
	env.Profile = p.Name()
	env.Meta["profile"] = p.Name()
	meta, _ := env.Meta["gb28181"].(Meta)
	if env.ContentType == "" && len(env.Payload) > 0 {
		env.ContentType = InferContentType(env.Payload)
	}
	if env.Header == nil {
		env.Header = map[string][]string{}
	}
	if env.ContentType != "" && len(env.Header["Content-Type"]) == 0 {
		env.Header["Content-Type"] = []string{env.ContentType}
	}
	if meta.Subject.Raw != "" && len(env.Header["Subject"]) == 0 {
		env.Header["Subject"] = []string{meta.Subject.Raw}
	}
	if StringValue(env.Meta["message_type"]) == "" && meta.MessageType != "" {
		env.Meta["message_type"] = meta.MessageType
	}
	if StringValue(env.Meta["method"]) == "" {
		env.Meta["method"] = FallbackString(meta.Method, DefaultMethodByPayload(env.Payload))
	}
	if StringValue(env.Meta["request_uri"]) == "" {
		env.Meta["request_uri"] = FallbackString(meta.RequestURI, "sip:device@invalid")
	}
	if env.Meta["status_code"] == nil && meta.StatusCode > 0 {
		env.Meta["status_code"] = meta.StatusCode
	}
	if env.Meta["message_type"] == nil && env.Meta["status_code"] == nil {
		env.Meta["message_type"] = "request"
	}
	return nil
}

func looksLikeStandardGB28181Signaling(view sipprofile.MessageView) bool {
	if view == nil {
		return false
	}
	method := strings.ToUpper(strings.TrimSpace(view.Method()))
	if method == "" {
		method = methodFromCSeq(view.Header("CSeq"))
	}
	switch method {
	case "REGISTER", "MESSAGE", "SUBSCRIBE", "NOTIFY", "INVITE", "ACK", "BYE":
	default:
		return false
	}
	for _, candidate := range []string{view.RequestURI(), view.Header("From"), view.Header("To"), view.Header("Contact"), view.Header("Subject")} {
		if looksLikeGB28181DeviceRef(candidate) {
			return true
		}
	}
	return false
}

func looksLikeGB28181DeviceRef(raw string) bool {
	user := extractSIPUser(raw)
	if user == "" {
		user = strings.TrimSpace(raw)
	}
	user = strings.Trim(user, "<>\"'")
	if len(user) < 8 || len(user) > 32 {
		return false
	}
	digits := 0
	for _, r := range user {
		if unicode.IsDigit(r) {
			digits++
			continue
		}
		if r == ':' || r == '@' || r == ';' || r == '>' || unicode.IsSpace(r) {
			break
		}
		return false
	}
	return digits >= 8
}

func extractSIPUser(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	start := strings.Index(strings.ToLower(trimmed), "sip:")
	if start >= 0 {
		trimmed = trimmed[start+4:]
	}
	if idx := strings.IndexAny(trimmed, "@;> "); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return strings.TrimSpace(strings.Trim(trimmed, "<>\"'"))
}

func methodFromCSeq(value string) string {
	parts := strings.Fields(strings.TrimSpace(value))
	if len(parts) < 2 {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(parts[1]))
}
