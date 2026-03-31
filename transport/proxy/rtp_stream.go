package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"httpoversip/transport"
	"httpoversip/transport/filetransfer"
)

func (s *Service) shouldUseRTPDataPlane(prepared *PreparedRequest) bool {
	if s == nil || prepared == nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(prepared.Method), http.MethodGet) || prepared.HasBody() || strings.TrimSpace(prepared.Headers.Get(InternalRangeFetchHeader)) != "" {
		return false
	}
	return true
}

func (s *Service) executeLargeObjectRTPStream(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	if s == nil || prepared == nil {
		return nil, fmt.Errorf("nil rtp stream request")
	}
	if s.rtpPortPool == nil {
		return nil, fmt.Errorf("rtp port pool is not configured")
	}
	profile := s.resolveRTPExecutionProfile(prepared)
	listenIP := strings.TrimSpace(s.options.LocalMediaIP)
	if listenIP == "" {
		listenIP = "0.0.0.0"
	}
	transferID := compactTransferSessionID(buildRequestID(prepared) + "|rtp")
	runtimeID := firstNonEmpty(derivedReliableSessionID(buildRequestID(prepared)+"-xfer-open"), transferID)
	receiver, err := filetransfer.NewReceiver(listenIP, s.rtpPortPool, transferID, profile.FirstDataTimeout, profile.IdleTimeout)
	if err != nil {
		return nil, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	transferStartedAt := time.Now().UTC()
	windowBytes := s.resolveTransferWindowBytes(prepared)
	deviceWindowBytes := s.resolveDeviceWindowBytes(prepared)
	advert := rtpOpenAdvert{ListenIP: receiver.ListenIP(), ListenPort: receiver.Port(), TransferID: transferID, PayloadBytes: profile.PayloadBytes, Profile: "filetransfer-v1"}
	preflightOpen := buildTransferOpenControlWithRTP(prepared, windowBytes, advert, runtimeID)
	if err := validateTransferControlSchema(preflightOpen); err != nil {
		cancel()
		_ = receiver.Close()
		return nil, err
	}
	if err := s.enforceTransferControlBudget(prepared, preflightOpen); err != nil {
		cancel()
		_ = receiver.Close()
		return nil, err
	}
	sessionFSM := NewReliableSessionFSM(buildRequestID(prepared)+"-xfer-open", runtimeID)

	remote := remoteTransferSession{ID: runtimeID, DeliveryFamily: "rtp", RTPTransferID: advert.TransferID, RTPPayloadBytes: advert.PayloadBytes, RTPProfile: advert.Profile, Headers: make(http.Header)}
	remoteTransferID := strings.TrimSpace(remote.RTPTransferID)
	receivePacketSampler := &packetLogSampler{}

	if s.transfers != nil {
		streamSession := TransferSession{ID: runtimeID, MappingID: strings.TrimSpace(prepared.MappingID), DeviceID: strings.TrimSpace(prepared.Mapping.DeviceID), Category: transferCategoryFromPrepared(prepared), Method: strings.TrimSpace(prepared.Method), RangeStart: 0, RangeEnd: 0, TotalLength: 0, ChunkSizeBytes: int64(maxInt(1, profile.PayloadBytes)), WindowBytes: windowBytes, DeviceWindowBytes: deviceWindowBytes, DeliveryMode: profile.DeliveryMode}
		s.transfers.begin(streamSession, cancel)
		if err := s.transfers.markOpenSent(runtimeID); err != nil {
			cancel()
			_ = receiver.Close()
			return nil, err
		}
		if err := s.transfers.markFirstDataPending(runtimeID); err != nil {
			cancel()
			_ = receiver.Close()
			return nil, err
		}
	}
	_ = sessionFSM.MarkOpenSent()
	transport.LogBusinessEvent(s.logger, "open_sent", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "selected_mode", profile.DeliveryMode, "transfer_session_id", runtimeID, "rtp_transfer_id", advert.TransferID, "rtp_payload_bytes", advert.PayloadBytes, "open_timeout_ms", profile.OpenTimeout.Milliseconds(), "first_data_timeout_ms", profile.FirstDataTimeout.Milliseconds(), "idle_timeout_ms", profile.IdleTimeout.Milliseconds(), "body_copy_timeout_ms", profile.BodyCopyTimeout.Milliseconds())

	openCtx, openCancel := context.WithTimeout(streamCtx, profile.OpenTimeout)
	ack, openErr := s.openRemoteTransferSessionRTP(openCtx, prepared, windowBytes, advert, runtimeID)
	openCancel()
	if openErr != nil {
		transport.LogBusinessEvent(s.logger, "open_invalid", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "reason", openErr.Error())
		if s.transfers != nil {
			s.transfers.markFailed(runtimeID, classifyTransferFailedStage(openErr, "open_invalid"), openErr)
			s.transfers.finish(runtimeID, openErr)
		}
		cancel()
		_ = receiver.Close()
		return nil, openErr
	}
	if ack.TotalLength > 0 {
		remote.TotalLength = ack.TotalLength
	}
	if ack.Headers != nil {
		remote.Headers = ack.Headers.Clone()
	}
	remote.DeliveryFamily = firstNonEmpty(strings.TrimSpace(ack.DeliveryFamily), remote.DeliveryFamily)
	remote.RTPTransferID = firstNonEmpty(strings.TrimSpace(ack.RTPTransferID), remote.RTPTransferID)
	if ack.RTPPayloadBytes > 0 {
		remote.RTPPayloadBytes = ack.RTPPayloadBytes
	}
	remote.RTPProfile = firstNonEmpty(strings.TrimSpace(ack.RTPProfile), remote.RTPProfile)
	remoteTransferID = strings.TrimSpace(remote.RTPTransferID)
	if err := sessionFSM.MarkOpenAccepted(); err == nil && s.transfers != nil {
		_ = s.transfers.markOpenAcked(runtimeID)
	}
	transport.LogBusinessEvent(s.logger, "open_acked", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "transfer_total_length", remote.TotalLength, "delivery_family", remote.DeliveryFamily, "rtp_payload_bytes", remote.RTPPayloadBytes, "session_control_type", sessionControlTypeOpenAck, "session_status", sessionControlStatusAccepted)

	headers := make(http.Header)
	copyResponseHeaders(headers, remote.Headers)
	headers.Set("Accept-Ranges", "bytes")
	headers.Del("Content-Range")
	headers.Set(DownloadTransferIDHeader, firstString(prepared.Headers.Get(DownloadTransferIDHeader), remote.ID, transferID))
	if remote.TotalLength > 0 {
		headers.Set("Content-Length", strconv.FormatInt(remote.TotalLength, 10))
	}

	pr, pw := io.Pipe()
	var finishOnce sync.Once
	closeRemote := func() error {
		err := s.closeRemoteTransferSessionWithTimeout(prepared, remote.ID, 2*time.Second)
		if err != nil {
			transport.LogBusinessEvent(s.logger, "close_ack_failed", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "error", err.Error())
			return err
		}
		transport.LogBusinessEvent(s.logger, "close_acked", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID)
		_ = sessionFSM.MarkClosed()
		return nil
	}
	failTransfer := func(stage string, transferErr error) {
		finishOnce.Do(func() {
			transport.LogBusinessEvent(s.logger, "close_sent", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID)
			_ = sessionFSM.MarkCloseSent()
			if s.transfers != nil {
				if err := s.transfers.markCloseSent(runtimeID); err != nil {
					stage = "lifecycle_transition"
					transferErr = err
				}
			}
			if err := closeRemote(); err == nil && s.transfers != nil {
				if err := s.transfers.markCloseAcked(runtimeID); err != nil {
					stage = "lifecycle_transition"
					transferErr = err
				}
			}
			if s.transfers != nil {
				s.transfers.markFailed(runtimeID, stage, transferErr)
				s.transfers.finish(runtimeID, transferErr)
			}
			_ = sessionFSM.MarkFailed(transferErr)
			transport.LogBusinessEvent(s.logger, "request_failed_by_stage", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "failed_stage", stage, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "error", transferErr.Error())
			_ = pw.CloseWithError(transferErr)
		})
	}
	completeTransfer := func() {
		finishOnce.Do(func() {
			transport.LogBusinessEvent(s.logger, "body_copy_finished", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID)
			if s.transfers != nil {
				if err := s.transfers.markBodyCopyFinished(runtimeID); err != nil {
					stage := "lifecycle_transition"
					s.transfers.markFailed(runtimeID, stage, err)
					s.transfers.finish(runtimeID, err)
					transport.LogBusinessEvent(s.logger, "request_failed_by_stage", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "failed_stage", stage, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "error", err.Error())
					_ = pw.CloseWithError(err)
					return
				}
			}
			transport.LogBusinessEvent(s.logger, "close_sent", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID)
			_ = sessionFSM.MarkCloseSent()
			if s.transfers != nil {
				if err := s.transfers.markCloseSent(runtimeID); err != nil {
					stage := "lifecycle_transition"
					s.transfers.markFailed(runtimeID, stage, err)
					s.transfers.finish(runtimeID, err)
					transport.LogBusinessEvent(s.logger, "request_failed_by_stage", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "failed_stage", stage, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "error", err.Error())
					_ = pw.CloseWithError(err)
					return
				}
			}
			closeErr := closeRemote()
			if closeErr == nil && s.transfers != nil {
				if err := s.transfers.markCloseAcked(runtimeID); err != nil {
					stage := "lifecycle_transition"
					s.transfers.markFailed(runtimeID, stage, err)
					s.transfers.finish(runtimeID, err)
					transport.LogBusinessEvent(s.logger, "request_failed_by_stage", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "failed_stage", stage, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "error", err.Error())
					_ = pw.CloseWithError(err)
					return
				}
			}
			if s.transfers != nil {
				s.transfers.finish(runtimeID, nil)
			}
			transport.LogBusinessEvent(s.logger, "effective_throughput_bps", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "value", effectiveThroughputBPS(transferStartedAt, remote.TotalLength))
			_ = pw.Close()
		})
	}

	receiver.SetFirstDataCallback(func() {
		_ = sessionFSM.MarkFirstDataEstablished()
		transport.LogBusinessEvent(s.logger, "first_data_ready", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID)
		if s.transfers != nil {
			s.transfers.observeFirstByte(runtimeID)
			if err := s.transfers.markFirstDataReady(runtimeID); err != nil {
				failTransfer("lifecycle_transition", err)
				cancel()
				_ = receiver.Close()
				return
			}
		}
	})
	receiver.SetEndCallback(func() {
		transport.LogBusinessEvent(s.logger, "rtp_transfer_end_flag", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID)
		if s.transfers != nil {
			if err := s.transfers.markEOFPending(runtimeID); err != nil {
				failTransfer("lifecycle_transition", err)
				cancel()
				_ = receiver.Close()
			}
		}
	})
	receiver.SetPacketObserver(func(event filetransfer.PacketReceiveEvent) {
		count, shouldLog := receivePacketSampler.observe(event.Flags)
		if !shouldLog {
			return
		}
		fields := []any{"request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID}
		fields = append(fields, packetReceiveLogFields(event, count)...)
		transport.LogBusinessEvent(s.logger, "rtp_packet_received", fields...)
	})

	bodyCopyWatchdog := newTransferProgressWatchdog(profile.BodyCopyTimeout, func() {
		_ = pw.CloseWithError(fmt.Errorf("%w", ErrTransferBodyCopyTimeout))
		cancel()
	})
	bodyCopyWatchdog.Start(streamCtx)
	trackedWriter := &progressPipeWriter{dst: pw, onProgress: func(n int) {
		bodyCopyWatchdog.MarkProgress()
		if s.transfers != nil {
			s.transfers.observeStreamProgress(runtimeID, int64(n))
		}
	}}

	go func() {
		defer cancel()
		defer bodyCopyWatchdog.Stop()
		err := func() error {
			defer receiver.Close()
			_, err := receiver.CopyToWriter(streamCtx, trackedWriter)
			return err
		}()
		if err != nil {
			failTransfer(classifyTransferFailedStage(err, "rtp_body_copy"), err)
			return
		}
		completeTransfer()
	}()

	transport.LogBusinessEvent(s.logger, "delivery_mode_selected", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", prepared.Mapping.DeviceID, "configured_mode", strings.TrimSpace(s.options.TunnelDeliveryMode), "selected_mode", profile.DeliveryMode, "execution_chain", "rtp_stream", "transfer_session_id", remote.ID, "rtp_transfer_id", remoteTransferID, "listen_ip", advert.ListenIP, "listen_port", advert.ListenPort, "rtp_payload_bytes", advert.PayloadBytes, "transfer_total_length", remote.TotalLength)

	body := newAbortableReadCloser(pr, func() {
		if s.transfers != nil {
			s.transfers.abort(runtimeID, "client_cancel")
		} else {
			cancel()
		}
	})
	contentLength := remote.TotalLength
	if contentLength <= 0 {
		contentLength = -1
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: headers, Body: body, ContentLength: contentLength}, nil
}

func (s *Service) openRemoteTransferSessionRTP(ctx context.Context, prepared *PreparedRequest, windowBytes int64, advert rtpOpenAdvert, sessionID string) (remoteTransferSession, error) {
	resp, err := executePreparedTransferControl(ctx, s, prepared, buildTransferOpenControlWithRTP(prepared, windowBytes, advert, sessionID))
	if err != nil {
		return remoteTransferSession{}, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	ack, parseErr := parseTransferSessionResponse(resp)
	if parseErr == nil {
		return ack, nil
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		fallback := remoteTransferSession{
			ID:              firstNonEmpty(strings.TrimSpace(sessionID), compactTransferSessionID(strings.TrimSpace(prepared.RequestID)+"|rtp")),
			Direction:       transferDirectionDownload,
			DeliveryFamily:  "rtp",
			RTPTransferID:   strings.TrimSpace(advert.TransferID),
			RTPPayloadBytes: advert.PayloadBytes,
			RTPProfile:      firstString(strings.TrimSpace(advert.Profile), "filetransfer-v1"),
			Headers:         resp.Header.Clone(),
		}
		if fallback.Headers == nil {
			fallback.Headers = make(http.Header)
		}
		fallback.Headers.Set(transferDeliveryFamilyHeader, "rtp")
		fallback.Headers.Set(transferRTPTransferIDHeader, fallback.RTPTransferID)
		fallback.Headers.Set(transferRTPPayloadBytesHeader, strconv.Itoa(fallback.RTPPayloadBytes))
		fallback.Headers.Set(transferRTPProfileHeader, fallback.RTPProfile)
		fallback.Headers.Set(transferSessionIDHeader, fallback.ID)
		return fallback, nil
	}
	return remoteTransferSession{}, parseErr
}
