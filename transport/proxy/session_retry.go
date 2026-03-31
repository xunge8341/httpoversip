package proxy

import (
	"context"
	"time"
)

type sessionRetryPolicy struct {
	MaxAttempts    int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
}
type sessionRetryer struct{ policy sessionRetryPolicy }

func defaultSessionOpenRetryPolicy(openTimeout time.Duration) sessionRetryPolicy {
	backoff := openTimeout / 4
	if backoff <= 0 {
		backoff = 2 * time.Second
	}
	if backoff > 3*time.Second {
		backoff = 3 * time.Second
	}
	return sessionRetryPolicy{MaxAttempts: 2, InitialBackoff: backoff, MaxBackoff: 5 * time.Second}
}

func (r sessionRetryer) Run(ctx context.Context, fn func(context.Context, int) error) error {
	attempts := r.policy.MaxAttempts
	if attempts <= 0 {
		attempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		if ctx.Err() != nil {
			if lastErr != nil {
				return lastErr
			}
			return ctx.Err()
		}
		if err := fn(ctx, attempt); err != nil {
			lastErr = err
			if attempt == attempts {
				break
			}
			delay := r.policy.InitialBackoff
			if delay <= 0 {
				continue
			}
			t := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				t.Stop()
				if lastErr != nil {
					return lastErr
				}
				return ctx.Err()
			case <-t.C:
			}
			continue
		}
		return nil
	}
	return lastErr
}
