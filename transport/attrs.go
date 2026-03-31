package transport

import (
	"strconv"
	"strings"
)

const (
	AttrReliable  = "reliable"
	AttrPriority  = "priority"
	AttrFECMode   = "fec_mode"
	AttrFECState  = "fec_state"
	AttrAuthToken = "auth_token"

	AttrMessageType = "message_type"
	AttrMethod      = "method"
	AttrRequestURI  = "request_uri"
	AttrStatusCode  = "status_code"
	AttrReason      = "reason"
	AttrPath        = "path"
	AttrProfile     = "profile"
	AttrStartLine   = "start_line"

	AttrTraceID        = "trace_id"
	AttrRequestID      = "request_id"
	AttrSessionID      = "session_id"
	AttrResourceCode   = "resource_code"
	AttrProxyMappingID = "mapping_id"
	AttrMappingID      = AttrProxyMappingID
	AttrSequence       = "sequence"
	AttrDirection      = "direction"
	AttrLocalAddr      = "local_addr"
	AttrPeerAddr       = "peer_addr"
	AttrTransport      = "transport"

	AttrGB28181     = "gb28181"
	AttrTunnelStage = "tunnel_stage"
)

func CloneAttrs(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func SetAttrIfAbsent(attrs map[string]any, key string, value any) {
	if attrs == nil {
		return
	}
	if _, ok := attrs[key]; ok {
		return
	}
	attrs[key] = value
}

func AttrString(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	switch v := attrs[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case []byte:
		return strings.TrimSpace(string(v))
	default:
		return ""
	}
}

func AttrBool(attrs map[string]any, key string) bool {
	if attrs == nil {
		return false
	}
	switch v := attrs[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	default:
		return false
	}
}

func AttrInt(attrs map[string]any, key string, fallback int) int {
	if attrs == nil {
		return fallback
	}
	switch v := attrs[key].(type) {
	case int:
		return v
	case int8:
		return int(v)
	case int16:
		return int(v)
	case int32:
		return int(v)
	case int64:
		return int(v)
	case uint:
		return int(v)
	case uint8:
		return int(v)
	case uint16:
		return int(v)
	case uint32:
		return int(v)
	case uint64:
		return int(v)
	case float32:
		return int(v)
	case float64:
		return int(v)
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return fallback
		}
		parsed, err := strconv.Atoi(trimmed)
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}
