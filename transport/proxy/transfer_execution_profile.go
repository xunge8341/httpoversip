package proxy

import (
	"fmt"
	"strings"
	"time"
)

type rtpExecutionProfile struct {
	DeliveryMode     string
	PayloadBytes     int
	OpenTimeout      time.Duration
	FirstDataTimeout time.Duration
	IdleTimeout      time.Duration
	BodyCopyTimeout  time.Duration
}

func (s *Service) resolveRTPExecutionProfile(prepared *PreparedRequest) rtpExecutionProfile {
	profile := rtpExecutionProfile{
		DeliveryMode:     "rtp-stream",
		PayloadBytes:     s.options.RTPPayloadBytes,
		OpenTimeout:      firstPositive(s.options.RTPOpenTimeout, 8*time.Second),
		FirstDataTimeout: firstPositive(s.options.RTPFirstDataTimeout, 10*time.Second),
		IdleTimeout:      firstPositive(s.options.RTPIdleTimeout, 15*time.Second),
		BodyCopyTimeout:  firstPositive(s.options.RTPBodyCopyTimeout, 30*time.Second),
	}
	if prepared == nil {
		return profile
	}
	if cap := minPositiveDuration(prepared.PendingWindow, prepared.RequestTimeout); cap > 0 {
		if profile.OpenTimeout > cap {
			profile.OpenTimeout = cap
		}
		if profile.BodyCopyTimeout > cap {
			profile.BodyCopyTimeout = cap
		}
	}
	if profile.BodyCopyTimeout < profile.IdleTimeout*2 {
		profile.BodyCopyTimeout = profile.IdleTimeout * 2
	}
	if profile.PayloadBytes <= 0 {
		profile.PayloadBytes = defaultRTPPayloadBytes
	}
	return profile
}

func validateRTPRemoteSession(remote remoteTransferSession) error {
	if strings.TrimSpace(remote.ID) == "" {
		return fmt.Errorf("missing transfer session id")
	}
	if !strings.EqualFold(strings.TrimSpace(remote.DeliveryFamily), "rtp") {
		return fmt.Errorf("transfer open ack did not switch to rtp delivery family")
	}
	if strings.TrimSpace(remote.RTPTransferID) == "" {
		return fmt.Errorf("transfer open ack missing rtp transfer id")
	}
	if remote.RTPPayloadBytes <= 0 {
		return fmt.Errorf("transfer open ack missing rtp payload bytes")
	}
	if strings.TrimSpace(remote.RTPProfile) == "" {
		return fmt.Errorf("transfer open ack missing rtp profile")
	}
	return nil
}

func effectiveThroughputBPS(start time.Time, bytes int64) int64 {
	if start.IsZero() || bytes <= 0 {
		return 0
	}
	elapsed := time.Since(start)
	if elapsed <= 0 {
		return 0
	}
	return int64(float64(bytes*8) / elapsed.Seconds())
}
