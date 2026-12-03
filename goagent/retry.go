package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"time"

	"github.com/rijojohn85/goagent/claude"
)

const (
	maxRetries = 5
	firstWait  = 2 * time.Second
)

type retrier struct {
	next messageSender
	log  io.Writer
	wait func(ctx context.Context, d time.Duration) error
}

func (r *retrier) Send(ctx context.Context, req claude.Request) (*claude.Response, error) {
	backoff := firstWait
	for i := 0; ; i++ {
		resp, err := r.next.Send(ctx, req)
		if err == nil {
			return resp, nil
		}
		if i >= maxRetries-1 {
			return resp, fmt.Errorf("max retries: %d reached. Error: %w", maxRetries, err)
		}
		var apiErr *claude.APIError
		if !errors.As(err, &apiErr) {
			return resp, err
		}
		if !apiErr.Retryable() {
			return resp, err
		}
		pause := getWaitWithJitter(backoff) // a new name: backoff itself must survive to double
		if apiErr.RetryAfter > 0 {
			pause = apiErr.RetryAfter
		}
		fmt.Fprintln(r.log, "Retryable error occurred, retrying...", "attempt:", i+1, "backoff:", pause)
		if err := r.wait(ctx, pause); err != nil {
			return resp, err
		}
		backoff *= 2
	}
}

// getWaitWithJitter returns a duration to wait with added jitter based on the backoff duration. with rand.N
func getWaitWithJitter(backoff time.Duration) time.Duration {
	pause := backoff/2 + rand.N(backoff/2)
	return pause
}

// newRetrier wraps next with the real clock.
func newRetrier(next messageSender, log io.Writer) *retrier {
	return &retrier{next: next, log: log, wait: sleep}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
