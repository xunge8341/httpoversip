package proxy

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	"httpoversip/transport/filetransfer"
)

type requestedRTPReceiver struct {
	ListenIP     string
	ListenPort   int
	TransferID   string
	PayloadBytes int
	Profile      string
}

func requestedRTPAdvert(control gb28181profile.DeviceControl) (requestedRTPReceiver, bool) {
	listenIP := strings.TrimSpace(requestMetadataValue(control, transferRTPListenIPHeader))
	listenPort := int(parseContentLength(requestMetadataValue(control, transferRTPListenPortHeader)))
	transferID := strings.TrimSpace(requestMetadataValue(control, transferRTPTransferIDHeader))
	payloadBytes := int(parseContentLength(requestMetadataValue(control, transferRTPPayloadBytesHeader)))
	profile := firstString(strings.TrimSpace(requestMetadataValue(control, transferRTPProfileHeader)), "filetransfer-v1")
	deliveryFamily := strings.TrimSpace(requestMetadataValue(control, transferDeliveryFamilyHeader))
	if deliveryFamily != "" && !strings.EqualFold(deliveryFamily, "rtp") {
		return requestedRTPReceiver{}, false
	}
	if listenIP == "" || listenPort <= 0 || transferID == "" {
		return requestedRTPReceiver{}, false
	}
	if payloadBytes <= 0 {
		payloadBytes = 1200
	}
	return requestedRTPReceiver{ListenIP: listenIP, ListenPort: listenPort, TransferID: transferID, PayloadBytes: payloadBytes, Profile: profile}, true
}

func (h *InboundTunnelRequestHandler) startRTPTransferSender(mapping Mapping, sessionID string, session *originTransferSession, advert requestedRTPReceiver) {
	if h == nil || session == nil || session.Prepared == nil {
		return
	}
	maxRuntime := maxDuration(2*time.Minute, session.Prepared.RequestTimeout, session.Prepared.PendingWindow)
	sendCtx, cancel := context.WithTimeout(context.Background(), maxRuntime)
	session.DataPlaneCancel = cancel

	targetPrepared := session.Prepared.CloneShallow()
	targetPrepared.Mapping = mapping
	targetPrepared.MappingID = mapping.MappingID
	targetPrepared.Method = http.MethodGet
	targetPrepared.Headers.Del("Range")
	targetPrepared.CompactedHeaders.Del("Range")
	targetPrepared.Headers.Set(InternalRangeFetchHeader, "true")
	targetPrepared.CompactedHeaders.Set(InternalRangeFetchHeader, "true")
	targetPrepared.MaxResponseBodyBytes = 0

	transport.LogBusinessEvent(h.logger, "rtp_transfer_started", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(targetPrepared.RequestID), "transfer_session_id", sessionID, "rtp_transfer_id", advert.TransferID, "remote_addr", net.JoinHostPort(advert.ListenIP, strconv.Itoa(advert.ListenPort)), "rtp_payload_bytes", advert.PayloadBytes)

	go func() {
		defer cancel()
		resp, err := h.executor.Execute(sendCtx, targetPrepared)
		if err != nil {
			transport.LogBusinessEvent(h.logger, "request_failed_by_stage", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(targetPrepared.RequestID), "transfer_session_id", sessionID, "rtp_transfer_id", advert.TransferID, "failed_stage", "rtp_sender_execute", "error", err.Error())
			return
		}
		defer resp.Body.Close()

		sender := filetransfer.NewSender(advert.PayloadBytes)
		packetSampler := &packetLogSampler{}
		sender.SetPacketObserver(func(event filetransfer.PacketSendEvent) {
			count, shouldLog := packetSampler.observe(event.Flags)
			if !shouldLog {
				return
			}
			fields := []any{"mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(targetPrepared.RequestID), "transfer_session_id", sessionID, "rtp_transfer_id", advert.TransferID}
			fields = append(fields, packetSendLogFields(event, count)...)
			transport.LogBusinessEvent(h.logger, "rtp_packet_sent", fields...)
		})
		bytesSent, packetsSent, err := sender.Send(sendCtx, net.JoinHostPort(advert.ListenIP, strconv.Itoa(advert.ListenPort)), sessionID, advert.TransferID, resp.Body)
		if err != nil {
			transport.LogBusinessEvent(h.logger, "request_failed_by_stage", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(targetPrepared.RequestID), "transfer_session_id", sessionID, "rtp_transfer_id", advert.TransferID, "failed_stage", "rtp_sender_send", "error", err.Error())
			return
		}

		transport.LogBusinessEvent(h.logger, "rtp_transfer_completed", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(targetPrepared.RequestID), "transfer_session_id", sessionID, "rtp_transfer_id", advert.TransferID, "bytes_sent", bytesSent, "packets_sent", packetsSent)
	}()
}

func maxDuration(values ...time.Duration) time.Duration {
	best := time.Duration(0)
	for _, value := range values {
		if value > best {
			best = value
		}
	}
	if best <= 0 {
		return 2 * time.Minute
	}
	return best
}
