package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rijojohn85/goagent/claude"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type answer struct {
	reply *claude.Response
	err   error
}

type fakeSender struct {
	got     []claude.Request
	answers []answer
}

func (f *fakeSender) Send(ctx context.Context, req claude.Request) (*claude.Response, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	f.got = append(f.got, req)
	return f.answers[len(f.got)-1].reply, f.answers[len(f.got)-1].err
}

func createResponse(text string) *claude.Response {
	return &claude.Response{
		Content:    []claude.ContentBlock{claude.TextBlock(text)},
		StopReason: "end_turn",
		Usage:      claude.Usage{InputTokens: 10, OutputTokens: 2},
	}
}

func TestRunReturnsMultipleResponses(t *testing.T) {
	answers := []answer{
		{
			reply: createResponse("Paris"),
			err:   nil,
		},
		{
			reply: createResponse("The population of Paris is 2.1 million."),
			err:   nil,
		},
	}
	inputs := strings.NewReader("What is the capital of France?\nWhat is it's population?\n")
	fake := &fakeSender{answers: answers}
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), fake, &stdout, &stderr, inputs)
	require.NoError(t, err)
	assert.Equal(t, "Paris\nThe population of Paris is 2.1 million.\n", stdout.String())
	assert.Equal(t, []claude.Message{
		{Role: "user", Content: []claude.ContentBlock{claude.TextBlock("What is the capital of France?")}},
		{Role: "assistant", Content: []claude.ContentBlock{claude.TextBlock("Paris")}},
		{Role: "user", Content: []claude.ContentBlock{claude.TextBlock("What is it's population?")}},
	}, fake.got[1].Messages)
}
func TestRunSurvivesABusyAPI(t *testing.T) {
	// A fake API that is busy for the first request, then answers.
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(529)
			w.Write([]byte(`{"type":"error","error":{"type":"overloaded_error",` +
				`"message":"Overloaded"},"request_id":"req_1"}`))
			return
		}
		w.Write([]byte(`{"content":[{"type":"text","text":"Hello!"}],"stop_reason":"end_turn"}`))
	}))
	t.Cleanup(server.Close)
	// The real client, wrapped the way main wraps it, but with a fake clock.
	client := claude.NewClient("test-key", server.URL, server.Client())
	var stdout, stderr bytes.Buffer
	sender := newRetrier(client, &stderr)
	sender.wait = (&waitRecorder{}).wait

	err := run(context.Background(), sender, &stdout, &stderr, strings.NewReader("Hi\n"))

	assert.NoError(t, err)
	assert.Equal(t, "Hello!\n", stdout.String()) // one question, one answer
	assert.Equal(t, 2, calls)                    // busy once, then fine
	assert.Contains(t, stderr.String(), "Retryable error occurred")
}
