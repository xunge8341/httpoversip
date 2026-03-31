package proxy

import (
	"net/http"
	"strings"
)

const minRangeFetchChunkBytes int64 = 4 * 1024

func isPlaybackPreparedRequest(prepared *PreparedRequest) bool {
	if prepared == nil {
		return false
	}
	for _, headers := range []http.Header{prepared.Headers, prepared.CompactedHeaders} {
		if isPlaybackHeaderSet(headers, PlaybackIntentHeader) {
			return true
		}
		if strings.EqualFold(strings.TrimSpace(headers.Get(DownloadProfileHeader)), "playback") {
			return true
		}
	}
	if prepared.TargetURL != nil {
		query := prepared.TargetURL.Query()
		if strings.EqualFold(strings.TrimSpace(query.Get("mode")), "playback") {
			return true
		}
	}
	path := ""
	if prepared.TargetURL != nil {
		path = prepared.TargetURL.Path
	}
	if strings.Contains(strings.ToLower(strings.TrimSpace(path)), "/playback") {
		return true
	}
	return false
}

func isPlaybackHeaderSet(headers http.Header, key string) bool {
	if headers == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(headers.Get(key))) {
	case "1", "true", "yes", "on", "playback":
		return true
	default:
		return false
	}
}
