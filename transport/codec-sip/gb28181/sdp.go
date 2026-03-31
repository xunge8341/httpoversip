package gb28181

import (
	"strconv"
	"strings"
)

func BuildRelaySDP(ip string, port int, subject string, deviceID string, direction string) []byte {
	direction = normalizeDirection(direction)
	lines := []string{
		"v=0",
		"o=" + sanitizeToken(deviceID, "device") + " 0 0 IN IP4 " + strings.TrimSpace(ip),
		"s=Play",
		"c=IN IP4 " + strings.TrimSpace(ip),
		"t=0 0",
		"m=video " + strconv.Itoa(port) + " RTP/AVP 96",
		"a=rtpmap:96 PS/90000",
		"a=" + direction,
		"y=" + buildSSRCString(deviceID),
	}
	if strings.TrimSpace(deviceID) != "" {
		lines = append(lines, "a=deviceid:"+strings.TrimSpace(deviceID))
	}
	if strings.TrimSpace(subject) != "" {
		lines = append(lines, "a=subject:"+strings.TrimSpace(subject))
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func normalizeDirection(direction string) string {
	switch strings.ToLower(strings.TrimSpace(direction)) {
	case "sendonly":
		return "sendonly"
	default:
		return "recvonly"
	}
}

func buildSSRCString(deviceID string) string {
	digits := strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, strings.TrimSpace(deviceID))
	if digits == "" {
		return "0000000001"
	}
	if len(digits) > 10 {
		digits = digits[len(digits)-10:]
	}
	if len(digits) < 10 {
		digits = strings.Repeat("0", 10-len(digits)) + digits
	}
	if digits == "0000000000" {
		return "0000000001"
	}
	return digits
}

func sanitizeToken(v, fallback string) string {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return fallback
	}
	trimmed = strings.ReplaceAll(trimmed, " ", "-")
	trimmed = strings.ReplaceAll(trimmed, ":", "-")
	return trimmed
}
