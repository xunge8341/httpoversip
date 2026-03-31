package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func (s *Service) executeUploadObjectTransfer(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	if s == nil || prepared == nil {
		return nil, fmt.Errorf("nil upload transfer request")
	}
	if s.inboundUploads != nil {
		s.inboundUploads.pruneExpired(time.Now().UTC(), s.options.TransferSessionIdleTimeout)
	}
	session, err := s.openRemoteUploadTransferSession(ctx, prepared)
	if err != nil {
		return nil, err
	}
	resumeOffset := session.ResumeOffset
	if session.AckOffset > resumeOffset {
		resumeOffset = session.AckOffset
	}
	if err := s.streamUploadTransferChunks(ctx, prepared, session, resumeOffset); err != nil {
		return nil, err
	}
	return s.closeRemoteUploadTransferSession(ctx, prepared, session.ID)
}

func (s *Service) openRemoteUploadTransferSession(ctx context.Context, prepared *PreparedRequest) (remoteTransferSession, error) {
	resp, err := executePreparedTransferControl(ctx, s, prepared, buildUploadTransferOpenControl(prepared))
	if err != nil {
		return remoteTransferSession{}, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	session, err := parseTransferSessionResponse(resp)
	if err != nil {
		return remoteTransferSession{}, err
	}
	if session.Direction == "" {
		session.Direction = transferDirectionUpload
	}
	if session.WindowBytes <= 0 {
		session.WindowBytes = normalizedRangeFetchChunkSize(s.options.RangeFetchChunkBytes)
	}
	return session, nil
}

func (s *Service) closeRemoteUploadTransferSession(ctx context.Context, prepared *PreparedRequest, sessionID string) (*http.Response, error) {
	resp, err := executePreparedTransferControl(ctx, s, prepared, buildUploadTransferCloseControl(prepared, sessionID))
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *Service) streamUploadTransferChunks(ctx context.Context, prepared *PreparedRequest, session remoteTransferSession, startOffset int64) error {
	if prepared == nil || prepared.BodyTempFile == "" {
		return fmt.Errorf("upload transfer requires spooled request body")
	}
	file, err := os.Open(prepared.BodyTempFile)
	if err != nil {
		return fmt.Errorf("open spooled upload body: %w", err)
	}
	defer file.Close()
	if startOffset > 0 {
		if _, err := file.Seek(startOffset, io.SeekStart); err != nil {
			return fmt.Errorf("seek spooled upload body: %w", err)
		}
	}
	chunkSize := normalizedRangeFetchChunkSize(s.options.RangeFetchChunkBytes)
	if session.WindowBytes > 0 && session.WindowBytes < chunkSize {
		chunkSize = session.WindowBytes
	}
	buf := make([]byte, chunkSize)
	offset := startOffset
	for {
		n, readErr := file.Read(buf)
		if n > 0 {
			resp, err := executePreparedTransferControl(ctx, s, prepared, buildUploadTransferChunkControl(prepared, session.ID, offset, append([]byte(nil), buf[:n]...)))
			if err != nil {
				return err
			}
			func() {
				defer resp.Body.Close()
				next, parseErr := parseTransferProgressResponse(resp)
				if parseErr != nil {
					err = parseErr
					return
				}
				if next.WindowBytes > 0 && next.WindowBytes != chunkSize {
					chunkSize = next.WindowBytes
					buf = make([]byte, chunkSize)
				}
				if next.ResumeOffset > offset+int64(n) || next.ResumeOffset < offset {
					offset = next.ResumeOffset
					_, err = file.Seek(offset, io.SeekStart)
					return
				}
				if next.AckOffset > offset {
					if next.AckOffset != offset+int64(n) {
						offset = next.AckOffset
						_, err = file.Seek(offset, io.SeekStart)
						return
					}
					offset = next.AckOffset
					return
				}
				offset += int64(n)
			}()
			if err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("read spooled upload body: %w", readErr)
		}
	}
	return nil
}
