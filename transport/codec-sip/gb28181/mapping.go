package gb28181

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	sipprofile "httpoversip/transport/codec-sip/profile"
)

func ExtractMeta(view sipprofile.MessageView) Meta {
	meta := Meta{}
	if view == nil {
		return meta
	}
	if view.IsRequest() {
		meta.MessageType = "request"
		meta.Method = strings.TrimSpace(view.Method())
		meta.RequestURI = strings.TrimSpace(view.RequestURI())
	} else {
		meta.MessageType = "response"
		meta.StatusCode = view.StatusCode()
	}
	meta.Subject = ParseSubject(view.Header("Subject"))
	contentType := strings.TrimSpace(view.Header("Content-Type"))
	body := view.BodyBytes()
	if maybeXMLPayload(contentType, body) {
		meta.CmdType, meta.SN, meta.DeviceID = parseXMLBody(body)
		if strings.EqualFold(meta.CmdType, "DeviceControl") {
			if control, err := ParseDeviceControl(body); err == nil {
				meta.TunnelStage = strings.TrimSpace(control.TunnelStage)
				meta.RequestID = strings.TrimSpace(control.RequestID)
				meta.BodyEncoding = strings.TrimSpace(control.BodyEncoding)
				meta.ChunkIndex = control.ChunkIndex
				meta.ChunkTotal = control.ChunkTotal
			}
		}
	}
	return meta
}
func maybeXMLPayload(contentType string, payload []byte) bool {
	contentType = strings.ToLower(strings.TrimSpace(contentType))
	return strings.Contains(contentType, "xml") || bytes.Contains(bytes.ToLower(payload), []byte("<cmdtype>"))
}
func parseXMLBody(payload []byte) (cmdType, sn, deviceID string) {
	lower := bytes.ToLower(payload)
	if bytes.Contains(lower, []byte("<control")) {
		if control, err := ParseDeviceControl(payload); err == nil {
			return strings.TrimSpace(control.CmdType), fmt.Sprintf("%d", control.SN), strings.TrimSpace(control.DeviceID)
		}
	}
	if bytes.Contains(lower, []byte("<query")) {
		if query, err := ParseCatalogQuery(payload); err == nil {
			return strings.TrimSpace(query.CmdType), fmt.Sprintf("%d", query.SN), strings.TrimSpace(query.DeviceID)
		}
	}
	if notify, err := ParseCatalog(payload); err == nil && strings.TrimSpace(notify.CmdType) != "" {
		return strings.TrimSpace(notify.CmdType), fmt.Sprintf("%d", notify.SN), strings.TrimSpace(notify.DeviceID)
	}
	if keepalive, err := ParseKeepalive(payload); err == nil && strings.TrimSpace(keepalive.CmdType) != "" {
		return strings.TrimSpace(keepalive.CmdType), fmt.Sprintf("%d", keepalive.SN), strings.TrimSpace(keepalive.DeviceID)
	}
	return "", "", ""
}
func InferContentType(payload []byte) string {
	lower := bytes.ToLower(payload)
	if bytes.Contains(lower, []byte("<cmdtype>")) || bytes.Contains(lower, []byte("<?xml")) {
		return "application/manscdp+xml"
	}
	if bytes.HasPrefix(lower, []byte("v=0")) {
		return "application/sdp"
	}
	return "application/manscdp+xml"
}
func DefaultMethodByPayload(payload []byte) string {
	if bytes.Contains(bytes.ToLower(payload), []byte("<cmdtype>")) {
		return "MESSAGE"
	}
	return "REGISTER"
}
func FirstHeader(headers map[string][]string, key string) string {
	for name, values := range headers {
		if strings.EqualFold(name, key) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}
func StringValue(v any) string {
	switch item := v.(type) {
	case string:
		return strings.TrimSpace(item)
	case []byte:
		return strings.TrimSpace(string(item))
	default:
		return ""
	}
}
func IntValue(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int32:
		return int(n)
	case int64:
		return int(n)
	case float64:
		return int(n)
	case string:
		parsed, _ := strconv.Atoi(strings.TrimSpace(n))
		return parsed
	default:
		return 0
	}
}
func FallbackString(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}
