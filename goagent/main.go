package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/rijojohn85/goagent/claude"
)

const (
	model        = "claude-haiku-5-5"
	maxTokens    = 1024
	apiURL       = "https://api.anthropic.com"
	apiKeyEnvVar = "ANTHROPIC_API_KEY"
	systemPrompt = "You are goagent, an assistant in a terminal. Answer in plain text, without Markdown. Keep answers short."
)

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "goagent: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	apiKey := os.Getenv(apiKeyEnvVar)
	if len(apiKey) == 0 {
		fail("Anthropic API key not set, export it as %s", apiKeyEnvVar)
	}
	client := claude.NewClient(apiKey, apiURL, &http.Client{Timeout: time.Minute * 2})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	retrier := newRetrier(client, os.Stderr)
	err := run(ctx, retrier, os.Stdout, os.Stderr, os.Stdin)
	if err != nil {
		fail("error: %v", err)
	}
}

type messageSender interface {
	Send(ctx context.Context, req claude.Request) (*claude.Response, error)
}

func run(ctx context.Context, sender messageSender, stdout, stderr io.Writer, stdin io.Reader) error {
	scanner := bufio.NewScanner(stdin)
	chat := &Chat{
		sender:  sender,
		history: []claude.Message{},
	}
	for {
		fmt.Fprintf(stderr, "> ")
		if !scanner.Scan() {
			break
		}
		prompt := strings.TrimSpace(scanner.Text())
		if prompt == "" {
			continue
		}
		response, err := chat.ask(ctx, prompt)
		if err != nil {
			fmt.Fprintf(stderr, "goagent: %v\n", err)
			continue
		}
		fmt.Fprintf(stdout, "%s", response.Text())
		fmt.Fprintf(stderr, "[stop: %s, tokens in: %d, out: %d]\n",
			response.StopReason, response.Usage.InputTokens, response.Usage.OutputTokens)
	}
	fmt.Fprintln(stderr, "Exiting goagent.")
	return scanner.Err()
}
