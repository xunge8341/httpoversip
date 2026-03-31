package domain

import "strings"

// ResponseMode 描述代理/资源链路的响应返回策略。
type ResponseMode string

const (
	ResponseAuto   ResponseMode = "auto"
	ResponseInline ResponseMode = "inline"
	ResponseNone   ResponseMode = "none"
	ResponseRTP    ResponseMode = "rtp"
)

func NormalizeResponseMode(mode ResponseMode) ResponseMode {
	switch strings.ToLower(strings.TrimSpace(string(mode))) {
	case string(ResponseInline):
		return ResponseInline
	case string(ResponseNone):
		return ResponseNone
	case string(ResponseRTP):
		return ResponseRTP
	case "", string(ResponseAuto):
		fallthrough
	default:
		return ResponseAuto
	}
}
