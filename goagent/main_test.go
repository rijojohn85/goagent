package main

import (
	"bytes"
	"context"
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
