package hostbuilder

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"httpoversip/gateway/repository"
	transportrtp "httpoversip/transport/rtp"
)

type runtimeConfigReloader struct {
	bootstrapPath string
	options       RuntimeConfigReloadOptions
	repository    repository.MutableRuntimeConfigRepository
	rtpService    *transportrtp.Service
	telemetry     *Telemetry
	logger        *slog.Logger
	runtime       *Runtime
	nextRetryAt   time.Time
}

func newRuntimeConfigReloader(options Options, repo repository.MutableRuntimeConfigRepository, rtpService *transportrtp.Service, telemetry *Telemetry, logger *slog.Logger, runtime *Runtime) *runtimeConfigReloader {
	if repo == nil || !options.RuntimeConfigReload.Enabled {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &runtimeConfigReloader{bootstrapPath: options.Bootstrap.Path, options: options.RuntimeConfigReload, repository: repo, rtpService: rtpService, telemetry: telemetry, logger: logger, runtime: runtime}
}

func (r *runtimeConfigReloader) Run(ctx context.Context) {
	if r == nil {
		return
	}
	if r.telemetry != nil {
		r.telemetry.SetComponentState("runtime-config-reloader", ComponentReady, false, fmt.Sprintf("poll_interval=%s", r.options.PollInterval))
	}
	ticker := time.NewTicker(r.options.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.check(ctx, time.Now())
		}
	}
}

func (r *runtimeConfigReloader) check(ctx context.Context, now time.Time) {
	if !r.nextRetryAt.IsZero() && now.Before(r.nextRetryAt) {
		return
	}
	currentState, err := r.repository.GetRuntimeConfigState(ctx)
	if err != nil {
		r.recordFailure(ctx, now, nil, "", fmt.Errorf("load current runtime config state: %w", err))
		return
	}
	snapshot, err := loadRuntimeConfigSourceSnapshot(r.bootstrapPath)
	if err != nil {
		r.recordFailure(ctx, now, currentState.SourceFiles, currentState.Fingerprint, err)
		return
	}
	if snapshot.Fingerprint == currentState.Fingerprint {
		return
	}
	if err := enforceRuntimeGuardrails(snapshot.Config, r.logger); err != nil {
		r.recordFailure(ctx, now, snapshot.SourceFiles, snapshot.Fingerprint, err)
		return
	}
	updatedState, err := r.repository.ReplaceRuntimeConfig(ctx, snapshot.Config, repository.RuntimeConfigMetadata{SourceFiles: snapshot.SourceFiles, Fingerprint: snapshot.Fingerprint, Reason: "hot-reloaded", LoadedAt: now})
	if err != nil {
		r.recordFailure(ctx, now, snapshot.SourceFiles, snapshot.Fingerprint, fmt.Errorf("replace runtime config: %w", err))
		return
	}
	if r.runtime != nil {
		r.runtime.applyRuntimeConfigSnapshot(snapshot)
	}
	if r.rtpService != nil {
		r.rtpService.UpdateOptions(buildRTPOptionsFromTransport(snapshot.Config.Transport))
	}
	if r.telemetry != nil {
		r.telemetry.ClearComponentError("runtime-config-reloader")
		r.telemetry.SetComponentState("runtime-config", ComponentReady, true, fmt.Sprintf("revision=%d profile=%s", updatedState.Revision, snapshot.Bootstrap.ProfileName))
		r.telemetry.SetComponentState("runtime-config-reloader", ComponentReady, false, fmt.Sprintf("revision=%d", updatedState.Revision))
	}
	r.nextRetryAt = time.Time{}
	r.logger.Info("runtime config hot reloaded", "revision", updatedState.Revision, "profile", snapshot.Bootstrap.ProfileName, "sources", snapshot.SourceFiles)
}

func (r *runtimeConfigReloader) recordFailure(ctx context.Context, failedAt time.Time, sourceFiles []string, fingerprint string, err error) {
	if err == nil {
		return
	}
	r.nextRetryAt = failedAt.Add(r.options.FailureBackoff)
	_, _ = r.repository.MarkReloadFailure(ctx, repository.RuntimeConfigFailure{SourceFiles: sourceFiles, Fingerprint: fingerprint, Err: err, FailedAt: failedAt})
	if r.telemetry != nil {
		r.telemetry.SetComponentError("runtime-config-reloader", false, err)
	}
	if r.logger != nil {
		r.logger.Warn("runtime config hot reload failed", "error", err, "retry_after", r.options.FailureBackoff)
	}
}
