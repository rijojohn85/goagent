# Concepts ledger

The reader writes all code (AGENTS.md). "First explained" = where the
concept got its full explanation in a "Your turn" box. Later uses get a
one-line reminder.

| Concept | First explained | Later uses |
|---|---|---|
| Messages API request (url, headers, model/max_tokens/messages) | Ch1 by hand + Step 2–3 | |
| Reply shape: content blocks list, stop_reason, usage | Ch1 by hand + Step 4 | |
| API error shape (`type: error`, `error.type`, message) | Ch1 "When it goes wrong" | |
| JSON struct tags, json.Marshal / Unmarshal, unknown fields skipped | Ch1 Step 2, Step 4 | |
| Anonymous (in-place) struct field | Ch1 Step 4 | |
| os.Args, strings.Join | Ch1 Step 2 | |
| stdout vs stderr, exit codes, os.Exit | Ch1 Step 2 | |
| variadic `args ...any` and `args...` | Ch1 Step 2 (fail) | |
| os.Getenv, env vars, keys out of code | Ch1 Step 3 | |
| http.NewRequestWithContext, Header.Set, Client{Timeout}, Do | Ch1 Step 3 | |
| context.Background (brief) | Ch1 Step 3 | Ch12 full |
| defer resp.Body.Close | Ch1 Step 3 | |
| Client.Do: no error on non-2xx, check StatusCode | Ch1 Step 3 + Try it | |
| Makefile check/build, .PHONY, GO := $(shell which go) | Ch1 Step 1 | |
| DRY (named at fail) | Ch1 Step 2 | |
| zsh glob on unquoted `?` | Ch1 Step 2 | |
| Go packages, import path = module + folder, exported = capital letter | Ch2 Step 1 | |
| Content as list of blocks both directions (string = shorthand) | Ch2 Step 1 | Ch3, Ch6 |
| `omitempty` JSON tag | Ch2 Step 1 | |
| Methods, pointer receivers | Ch2 Step 1 (+ fakeSender note) | |
| error interface, own error type (APIError), errors.As | Ch2 Step 2, Q4 | Ch4 |
| Anonymous struct as a local variable type | Ch2 Step 2 | |
| %d vs %s, %!s(int=...) | Ch2 Step 2 | |
| Dependency injection (NewClient params) | Ch2 Step 3 | |
| fmt.Errorf %w, packages return errors not exit | Ch2 Step 3 | |
| httptest.NewServer / URL / Client / Close, HandlerFunc | Ch2 Step 4 | |
| _test.go, TestXxx, testify require vs assert, JSONEq, ErrorAs, EqualError | Ch2 Step 4/5 | |
| assert only (not require) inside handler goroutine | Ch2 Step 4 | |
| t.Cleanup, test helper (DRY), arrange-act-assert | Ch2 Step 4 | |
| go mod tidy (after writing imports), go.sum | Ch2 Step 4 | |
| Break a test on purpose to see it fail | Ch2 Step 4 | |
| Interfaces satisfied implicitly; dependency inversion (interface lives with user) | Ch2 Step 5 | Ch6, Ch7, Ch15 |
| io.Writer, bytes.Buffer for capturing output | Ch2 Step 5 | |
| run(...) error pattern; main only wires + exits | Ch2 Step 5 | |
| API is stateless: send the whole history every request; tokens in grow | Ch3 intro + Try it | Ch6, Ch13 |
| System prompt (top-level `system`, not a message) | Ch3 Step 1 | |
| stdin, io.Reader, strings.NewReader, bufio.Scanner (Scan/Text/Err), Ctrl-D | Ch3 Step 2 | |
| Roll back a failed turn; consecutive same-role turns get merged | Ch3 Step 2 | Ch6 |
| Prompts/stats on stderr, answers on stdout (2>/dev/null) | Ch3 Step 2 + Try it | |
| Slices share arrays (length/capacity); slices.Clone when keeping one | Ch3 Step 2 | Ch3 Step 4 |
| Fake with scripted answers + recorded requests | Ch3 Step 2 | Ch4, Ch6 |
| Single responsibility (named at chat vs run split); tests survive the split | Ch3 Step 3 | |
| Thinking blocks (adaptive, on by default, display omitted, signature) | Ch3 Step 4 | Ch6 |
| json.Marshaler / Unmarshaler, json.RawMessage, `type plain T` trick, copy data | Ch3 Step 4 | |
| Write the failing test first for a flaky bug | Ch3 Step 4 | |
| Response headers: curl -i, http.Header.Get, w.Header().Set before WriteHeader | Ch4 intro + Step 1 | |
| Retryable vs not (429/5xx/529 vs 400/401/404); retry-after, x-should-retry | Ch4 intro + Step 1 | Ch5 (mid-stream errors) |
| switch (value cases, no fall-through; bare switch, comma cases) | Ch4 Step 1 | |
| strconv.Atoi; time.Duration math and conversion | Ch4 Step 1 | |
| Table tests, t.Run, go test -v -run 'A|B', subtest names | Ch4 Step 1 | |
| Wrapper that satisfies the same interface (retrier around messageSender) | Ch4 Step 2 | Ch7 |
| Backoff (doubling) + jitter; math/rand/v2 rand.N (generic) | Ch4 Step 2 | |
| Function-typed struct field; method value (clock.wait) | Ch4 Step 2 | Ch7 |
| Faking the clock (waitRecorder) | Ch4 Step 2 | Ch12 |
| t.Helper; assert.GreaterOrEqual/Less; assert.ErrorIs / errors.Is; for range N | Ch4 Step 2 | |
| Channels (brief), select, time.After, ctx.Done/ctx.Err, context.WithCancel | Ch4 Step 3 | Ch11, Ch12 full |
| Open/closed (named at the retrier: run/chat untouched) | Ch4 Step 3 | Ch7 |
| Streaming: "stream": true, text/event-stream, event kinds, deltas, cumulative usage | Ch5 intro | Ch6 (input_json_delta) |
| SSE format by hand (WHATWG rules): blank line ends event, Cut at first colon, comments, joined data lines | Ch5 Step 1 | Ch17 (MCP over HTTP) |
| strings.Cut, strings.TrimPrefix, strings.Join | Ch5 Step 1 | |
| Whoever reads the body closes it (post returns unread body) | Ch5 Step 2 | |
| DRY split of Send into post (tests survive the split) | Ch5 Step 2 | |
| map[string]any, comma-ok type assertion, delete on a map, nil map can't be written | Ch5 Step 2 | Ch7 |
| Small decode-only structs per event; json.Marshal sorts map keys; assert.JSONEq | Ch5 Step 2 | |
| Error event mid-stream reuses newAPIError (DRY); not retryable (half shown) | Ch5 Step 2 | |
| Value parameter is a copy (req.Stream = true in Stream) | Ch5 Step 2 | |
| Adapter type (streamer: Stream -> Send); function literal | Ch5 Step 3 | Ch7, Ch15 |
| Printing moves to whoever sees the words first; fake prints like the real one | Ch5 Step 3 | |
