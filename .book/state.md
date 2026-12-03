# Book state: Build Your Own Agent Harness in Go

Any agent picking this book up: read `AGENTS.md`, then this file, then
`concepts.md`. Update this file at every checkpoint (see the project-book
skill, references/book-state.md). If this file and the repo disagree, the
repo wins: fix this file.

## Book facts

- Title: Build Your Own Agent Harness in Go
- Teaches: building an AI agent harness in Go, by building `goagent`
- User's code: `~/goagent-book/goagent` (read only; the user writes it)
- Check command: `make check` (go vet + go test)
- Build the book: `mdbook build`; serve: `mdbook serve` (port 3000)
- API key for captures: `.env` (gitignored), `export ANTHROPIC_API_KEY=...`
- Decisions (user approved the outline and defaults, 2026-11-18):
  - Go 1.27 (1.27.4 current per go.dev/dl JSON, 2026-11-18). Why: user
    pointed out 1.27 is released; latest stable.
  - Provider: Claude only, raw `net/http`, no SDK. Why: the book teaches
    the wire format; a provider abstraction adds a chapter for little.
  - Model: `claude-haiku-5-5`; Sonnet 5.5 allowed. User rule: API calls
    use only Haiku or Sonnet, never Opus (2026-11-18).
  - API version header: `2026-10-21` (platform.claude.com migration guide).
  - MCP spec: `2026-07-28` (stateless; sessions removed from HTTP).
  - Tests: testify, a few per chapter where they earn it, from Ch2.
  - Deps: stdlib + testify only. No Anthropic SDK, no MCP SDK.
  - Walking skeleton: Ch6 = one tool, one round trip by hand (no loop);
    Ch7 = agent loop + tool registry. User decision 2026-12-03: tools
    first, then the loop.
  - **User writes all code; solutions collapsed in `<details>`** (see
    AGENTS.md). Terminal output stays visible.
  - Docs: always Context7 / live docs, never memory (user, 2026-11-18).
  - Audience: knows Go basics + shell + HTTP (assumed; outline approved).
- Doc sources used for Ch1: platform.claude.com/docs/en/api/messages
  (response shape, stop_reason values), .../api/migration-2026-10-21
  (version header), go.dev/doc/go1.27, Context7 /websites/pkg_go_dev_net_http
  (Client.Do: no error on non-2xx).

## Progress

| Ch | Title | Status |
|---|---|---|
| 0 | How this book works (outline) | written |
| 1 | Hello, model | done |
| 2 | Typed messages | done |
| 3 | A chat prompt | done |
| 4 | When the API says no | written (awaiting user) |
| 5 | Streaming | planned |
| 6 | One tool, one round trip (walking skeleton) | planned |
| 7 | The agent loop and a tool registry | planned |
| 8 | File tools | planned |
| 9 | The shell tool | planned |
| 10 | Asking permission | planned |
| 11 | Several tools at once | planned |
| 12 | Ctrl-C and cancelling | planned |
| 13 | Context size | planned |
| 14 | JSON-RPC by hand | planned |
| 15 | Handshake and tool list | planned |
| 16 | Calling MCP tools | planned |
| 17 | MCP over HTTP | planned |
| 18 | The real test | planned |

## Current work

- Chapter: 4, When the API says no
- Phase: written (awaiting user). File src/04-when-the-api-says-no.md;
  code in .book/scratch/ch04; captures 01-16 in .book/captures/ch04.
- Next: user types Ch4; then check their code read-only, mark done, write Ch5
  (streaming; promise: SSE by hand with bufio, build the same
  claude.Response from the pieces so chat is unchanged; gap = 4.2s silence
  for 708 tokens, capture 16).
- Design: APIError gains RetryAfter time.Duration (retry-after, whole
  seconds via strconv.Atoi) + unexported shouldRetry (x-should-retry) and
  method Retryable() (hint wins; else 408/409/429/>=500).
  newAPIError(status, header, body); helper retryAfter(header).
  main/retry.go: retrier{next messageSender, log io.Writer, wait func}
  wraps any messageSender; consts maxTries=5, firstWait=1s; backoff
  doubles, jitter = backoff/2 + rand.N(backoff/2); retry-after wins;
  gives up with "gave up after N tries: %w"; sleep(ctx,d) via select on
  time.After / ctx.Done; newRetrier(next, log). main wraps client.
  Tests: claude TestSendReadsRetryHeaders (httptest 429 retry-after 3),
  error_test TestRetryable (table, t.Run); retry_test: waitRecorder fake
  clock, assertBetween (t.Helper), 4 retrier tests + TestSleepStopsWhenCancelled;
  main_test TestRunSurvivesABusyAPI (httptest 529 then 200; gap test).
- Docs (web, 2026-12-03): platform.claude.com/docs/en/api/errors (status
  list, SDK retry rule 408/409/429/5xx, x-should-retry, retry-after,
  backoff 0.5-8s, 2 retries default); .../api/rate-limits (retry-after =
  seconds; spend-cap 429 has none). Context7 /websites/pkg_go_dev_go1_25_3
  (rand.N generic; time.After fine since Go 1.23).
- Real: account limit 13,000 req/min, so 429 can't be triggered; 404 carries
  x-should-retry: false (capture 02). Never show org/workspace id headers.
- User's code differs: Chat (exported), run(ctx, sender, stdout, stderr,
  stdin), createResponse (not textReply), module github.com/rijojohn85/goagent,
  Makefile has -count=1, fakeSender checks ctx.Err().

## User's code vs the book's

- Ch2 review (2026-11-23): make check green on Go 1.24.5. Bugs told to
  user: client.go Send uses context.Background() not ctx; main.go http
  Timeout 2*time.Second (book: 2 minutes). Nits: main has own apiURL const
  (use claude.DefaultBaseURL); main_test type-asserts err.(*APIError)
  after ErrorAs (use apiErr); Text() appends "\n" after each block and run
  prints with "%s" (book: join + Fprintln; same output for one block);
  bin/ untracked, not ignored; Makefile build still ./...; "useage" typo.
- Ch3 (in progress, 2026-11-23): user fixed ctx + timeout bugs. Fixed the
  thinking 400 their own way: ContentBlock gets `Thinking *string
  omitempty` + `Signature string omitempty` (pointer keeps "" on the wire).
  Verified against real API in a copy (turns 2+3 thought, all OK). Gap:
  redacted_thinking `data` and Ch6 tool_use fields need adding by hand;
  Ch6 must remind them. Chapter now mentions this approach (Step 4).
  run param order: (ctx, sender, stdout, stderr, stdin). Makefile build ->
  bin/goagent; test -count=1.

- Module path `github.com/rijojohn85/goagent` (book: `goagent`); imports
  of `goagent/claude` become `github.com/rijojohn85/goagent/claude`.
- Go 1.24.5 installed, go.mod says `go 1.24.5` (book: 1.27.4). Ch2 code
  works on 1.24; told user to upgrade.
- Makefile build is `go build ./...`: with 2 packages it writes NO binary
  (verified 2026-11-19). Told user to use `-o goagent .`.
- `fail("API returned %s: ...", resp.StatusCode)`: %s with int → prints
  `%!s(int=401)`; vet misses it (format is concatenated). Gone in Ch2.
- Split `usage` into its own named type already (book does it in Ch2).
- `goagent/goagent` binary is tracked in git (no ignore rule); told user.

## Open questions

- (none)

## Log

- 2026-11-18 Claude Code (Opus 5.5): outline approved; book repo created;
  Ch1 code built and verified in scratch with Go 1.27.4; Ch1 drafted with
  real failure captures; success captures blocked on API credit.
- 2026-11-18 Claude Code: switched the book to claude-haiku-5-5 (user rule);
  re-captured 01, 02, 08, 09, 11, 16, 17; still no credit (400).
- 2026-11-19 Claude Code: key has credit again; captured real successes
  (18–22) and filled the three Ch1 placeholders.
- 2026-11-19 Claude Code: user finished Ch1 (commit 08ed2c9); Ch1 done.
  Ch2 code built in scratch, all captures real; Ch2 written.
- 2026-11-23 Claude Code: user finished Ch2 (uncommitted in goagent/);
  reviewed, Ch2 done. Ch3 built in scratch; found thinking-block round-trip
  bug live, added raw-JSON ContentBlock as Step 4. All captures real.
- 2026-11-23 Claude Code: Ch3 written, awaiting user.
- 2026-11-23 Claude Code: verified user's Thinking/Signature fix; added it to Ch3 Step 4 as the alternative.
- 2026-12-03 Claude Code: session moved to ~/goagent-book. Ch3 Step 4: added
  plain-word aids (bank-letter example, why it fails only sometimes, a table
  of what each block is sent as, the endless-loop chain, whiteboard copy).
  03.tmpl.md is gone: src/03-chat-prompt.md is now the only source.
- 2026-12-03 Claude Code: outline changed (Ch6 one tool one round trip, Ch7 loop+registry; user). Ch3 marked done (user's make check green). Ch4 code built + captured; drafting.
- 2026-12-03 Claude Code: Ch4 written (src/04-when-the-api-says-no.md), mdbook build ok.
