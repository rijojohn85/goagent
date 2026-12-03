package main

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/rijojohn85/goagent/claude"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var overLoaded = &claude.APIError{
	StatusCode: 529,
	Type:       "overloaded",
	Message:    "Server is overloaded",
	RequestID:  "test-request-id",
}

type waitRecorder struct {
	waits []time.Duration
}

func (w *waitRecorder) wait(ctx context.Context, d time.Duration) error {
	w.waits = append(w.waits, d)
	return nil
}

func newTestRetrier(sender *fakeSender) (*retrier, *waitRecorder, *bytes.Buffer) {
	w := &waitRecorder{}
	buf := &bytes.Buffer{}
	r := &retrier{
		next: sender,
		wait: w.wait,
		log:  buf,
	}
	return r, w, buf
}

func TestRetrierTriesAgainWhenBusy(t *testing.T) {
	sender := &fakeSender{
		answers: []answer{
			{
				err: overLoaded,
			},
			{
				err: overLoaded,
			},
			{
				reply: createResponse("Hello"),
			},
		},
	}
	r, w, buf := newTestRetrier(sender)
	ctx := t.Context()
	resp, err := r.Send(ctx, claude.Request{})
	assert.NoError(t, err)
	assert.Equal(t, "Hello\n", resp.Text())
	assert.Equal(t, 2, len(w.waits))
	assertBetween(t, w.waits[0], firstWait/2, firstWait) // 1s to 2s
	assertBetween(t, w.waits[1], firstWait, 2*firstWait) // doubled: 2s to 4s
	assert.Contains(t, buf.String(), "Retryable error occurred")
}

func assertBetween(t *testing.T, value, min, max time.Duration) {
	if value < min || value > max {
		t.Errorf("expected value between %v and %v, got %v", min, max, value)
	}
}

func TestRetrierWaitsAsLongAsTheAPIAsks(t *testing.T) {
	tooFast := &claude.APIError{StatusCode: 429, Type: "rate_limit_error", RetryAfter: 3 * time.Second}
	sender := &fakeSender{answers: []answer{
		{err: tooFast},
		{reply: createResponse("Hello!")},
	}}
	r, clock, _ := newTestRetrier(sender)

	_, err := r.Send(context.Background(), claude.Request{})

	require.NoError(t, err)
	assert.Equal(t, []time.Duration{3 * time.Second}, clock.waits)
}

func TestRetrierGivesUpAfterMaxTries(t *testing.T) {
	sender := &fakeSender{}
	for range maxRetries {
		sender.answers = append(sender.answers, answer{err: overLoaded})
	}
	r, clock, _ := newTestRetrier(sender)

	_, err := r.Send(t.Context(), claude.Request{})

	assert.EqualError(t, err, fmt.Sprintf("max retries: %d reached. Error: API error 529 overloaded:Server is overloaded RequestID: test-request-id", maxRetries))
	assert.ErrorIs(t, err, overLoaded) // the API's error is still inside
	assert.Len(t, sender.got, maxRetries)
	assert.Len(t, clock.waits, maxRetries-1) // no wait after the last try
}

func TestRetrierDoesNotRetryAMistake(t *testing.T) {
	wrongKey := &claude.APIError{StatusCode: 401, Type: "authentication_error"}
	sender := &fakeSender{answers: []answer{{err: wrongKey}}}
	r, clock, log := newTestRetrier(sender)

	_, err := r.Send(t.Context(), claude.Request{})

	assert.Equal(t, wrongKey, err) // passed through unchanged
	assert.Len(t, sender.got, 1)
	assert.Empty(t, clock.waits)
	assert.Empty(t, log.String())
}
