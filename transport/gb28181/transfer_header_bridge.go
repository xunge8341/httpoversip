package gb28181

import (
	"strings"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

var promotedTransferHeaderNames = []string{
	"X-HOS-Transfer-Protocol",
	"X-HOS-Session-Control-Version",
	"X-HOS-Session-Control-Type",
	"X-HOS-Session-Control-Status",
	"X-HOS-Session-Request-ID",
	"X-HOS-Session-ID",
	"X-HOS-Session-Implicit-Establish",
	"X-HOS-Session-Total-Length-Mode",
	"X-HOS-Transfer-Session-ID",
	"X-HOS-Transfer-Offset",
	"X-HOS-Transfer-Length",
	"X-HOS-Transfer-Total-Length",
	"X-HOS-Transfer-Direction",
	"X-HOS-Transfer-Ack-Offset",
	"X-HOS-Transfer-Resume-Offset",
	"X-HOS-Transfer-Window-Bytes",
	"X-HOS-Transfer-Delivery-Family",
	"X-HOS-RTP-Listen-IP",
	"X-HOS-RTP-Listen-Port",
	"X-HOS-RTP-Transfer-ID",
	"X-HOS-RTP-Payload-Bytes",
	"X-HOS-RTP-Profile",
	"Content-Type",
	"ETag",
	"Last-Modified",
	"Accept-Ranges",
}

func siphonPromotedTransferHeaders(control *gb28181profile.DeviceControl) []gb28181profile.HeaderKV {
	if control == nil {
		return nil
	}
	promoted := make([]gb28181profile.HeaderKV, 0, len(promotedTransferHeaderNames))
	control.Headers = siphonPromotedHeaderItems(control.Headers, &promoted)
	control.RequestMetadata = siphonPromotedHeaderItems(control.RequestMetadata, &promoted)
	return promoted
}

func siphonPromotedHeaderItems(items []gb28181profile.HeaderKV, promoted *[]gb28181profile.HeaderKV) []gb28181profile.HeaderKV {
	if len(items) == 0 {
		return nil
	}
	kept := make([]gb28181profile.HeaderKV, 0, len(items))
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if isPromotedTransferHeader(key) {
			appendOrReplacePromotedHeader(promoted, key, item.Value)
			continue
		}
		kept = append(kept, item)
	}
	return kept
}

func mergePromotedTransferHeaders(packet *transport.Packet, control *gb28181profile.DeviceControl) {
	if packet == nil || control == nil {
		return
	}
	for _, key := range promotedTransferHeaderNames {
		for name, values := range packet.Headers {
			if !strings.EqualFold(strings.TrimSpace(name), key) || len(values) == 0 {
				continue
			}
			appendOrReplacePromotedHeader(&control.Headers, key, values[0])
			break
		}
	}
}

func isPromotedTransferHeader(key string) bool {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return false
	}
	for _, candidate := range promotedTransferHeaderNames {
		if strings.EqualFold(candidate, trimmed) {
			return true
		}
	}
	return false
}

func appendOrReplacePromotedHeader(items *[]gb28181profile.HeaderKV, key, value string) {
	if items == nil || strings.TrimSpace(key) == "" {
		return
	}
	for i := range *items {
		if strings.EqualFold(strings.TrimSpace((*items)[i].Key), strings.TrimSpace(key)) {
			(*items)[i].Value = strings.TrimSpace(value)
			return
		}
	}
	*items = append(*items, gb28181profile.HeaderKV{Key: strings.TrimSpace(key), Value: strings.TrimSpace(value)})
}
