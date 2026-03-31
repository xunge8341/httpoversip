package transport

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestIsSoftSendError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "abort", err: fmt.Errorf("wrapped: %w", ErrAbort), want: true},
		{name: "canceled", err: context.Canceled, want: true},
		{name: "deadline", err: context.DeadlineExceeded, want: true},
		{name: "auth string", err: errors.New(`filter stage "auth_filter" failed: transport aborted: invalid auth token`), want: true},
		{name: "other", err: errors.New("boom"), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isSoftSendError(tc.err); got != tc.want {
				t.Fatalf("isSoftSendError() = %v, want %v", got, tc.want)
			}
		})
	}
}
