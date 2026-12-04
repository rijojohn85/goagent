# Chapter 4: When the API says no

goagent can hold a conversation. But when the API is busy, goagent gives
up at once: it prints the error, and you type the question again. In this
chapter goagent learns to wait a moment and send the same request again,
but only when that might help.

New in this chapter: reading response headers, `switch`, tests written as
a table (`t.Run`), random numbers (`math/rand/v2`), a struct field that
holds a function, `select`, and a first real use of a cancelled
`context`.

## Where we are

1. ✓ **Talk to the model** (Chapters 1–2)
2. ▶ **Hold a conversation** (Chapters 3–5)
3. · Loop (Chapters 6–7)
4. · Tools (Chapters 8–11)
5. · Stay in control (Chapters 12–13)
6. · MCP (Chapters 14–18)

Here's the gap. We can't make the real API busy on demand, so here's a
fake one: it answers the first request with `529 overloaded_error`, the
error the real API sends when too many people are using it, and answers
normally after that. Chapter 3's goagent asks it one question. (You'll
write this test yourself in Step 3. For now, just read what it says.)

```sh
go test -run TestRunSurvivesABusyAPI .
```

```
--- FAIL: TestRunSurvivesABusyAPI (0.00s)
    main_test.go:119: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch04/main_test.go:119
        	Error:      	Not equal: 
        	            	expected: "Hello!\n"
        	            	actual  : ""
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1,2 +1 @@
        	            	-Hello!
        	            	 
        	Test:       	TestRunSurvivesABusyAPI
    main_test.go:120: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch04/main_test.go:120
        	Error:      	Not equal: 
        	            	expected: 2
        	            	actual  : 1
        	Test:       	TestRunSurvivesABusyAPI
FAIL
FAIL	goagent	0.015s
FAIL
```

No answer, and only one call. The API was busy for a moment, and would
have answered a second later, but goagent never asked again.

In a chat that's only annoying. In Chapter 7 goagent starts working on
its own: one question becomes many requests in a row, with tools run in
between. If any one of them hits a busy moment, the whole job stops
halfway. Agents that run for minutes need to ride out a busy second
without you.

By the end of this chapter you can:

- tell an error worth retrying (busy, too fast) from one that isn't
  (wrong key, bad request), using the status code and the API's own hints
- retry with a wait that grows each time, plus a little randomness
- add retrying around the client without changing `run` or `chat`
- test code that waits, without the test waiting

## Which errors are worth another try

Some errors mean "not now": the API is busy, or you're sending too fast.
The same request a little later will probably work. Others mean "never":
the key is wrong, or the request is broken. Sending it again gets the
same error, and wastes time.

The API's errors page lists every status code. The ones that matter here:

| Status | Error type | Meaning | Try again? |
|---|---|---|---|
| 400 | `invalid_request_error` | Something in the request is wrong | No |
| 401 | `authentication_error` | The key is wrong | No |
| 404 | `not_found_error` | No such thing (for example, a wrong model name) | No |
| 429 | `rate_limit_error` | Too many requests, too fast | Yes, after a wait |
| 500 | `api_error` | Something broke on Anthropic's side | Yes |
| 529 | `overloaded_error` | The API is busy for everyone | Yes |

The same page says what Anthropic's own client libraries do: they retry
408 (took too long), 409 (clashed with another request), 429, and every
status from 500 up. Before deciding, they look at two **headers**. A
header is a `name: value` line the server sends before the body:

- `x-should-retry: true` or `false`: the server's own answer to "is this
  worth trying again?". When it's there, it wins over the status code.
- `retry-after: 3`: wait this many seconds before trying again. The rate
  limits page says it comes with 429 errors.

We've never looked at headers, because `curl` hides them. `curl -i` shows
them. Here's a normal request, with most headers cut out:

```sh
curl -sS -i https://api.anthropic.com/v1/messages \
  -H "x-api-key: $ANTHROPIC_API_KEY" \
  -H "anthropic-version: 2026-10-21" \
  -H "content-type: application/json" \
  -d '{"model":"claude-haiku-5-5","max_tokens":64,"messages":[{"role":"user","content":"Say hi in one word."}]}'
```

```
HTTP/2 200 
date: Wed, 02 Dec 2026 23:58:26 GMT
content-type: application/json
anthropic-ratelimit-requests-limit: 13000
anthropic-ratelimit-requests-remaining: 12999
anthropic-ratelimit-requests-reset: 2026-12-02T23:58:26Z
request-id: req_011ChdoitADe5rA3yhSdpNL1

{"model":"claude-haiku-5-5","id":"msg_011ChdoitXYqx63tMsUupA33","type":"message","role":"assistant","content":[{"type":"text","text":"Hi!"}], ...}
```

The first line is the status. The `anthropic-ratelimit-` headers say how
much room is left: this account may send 13,000 requests a minute, and
has 12,999 left. That's also why we can't show a real 429 here: we'd have
to send 13,000 requests in a minute first. Your numbers depend on your
account.

Now the same request with a model that doesn't exist, `claude-haiku-9`:

```
HTTP/2 404 
date: Wed, 02 Dec 2026 23:58:27 GMT
content-type: application/json
x-should-retry: false
request-id: req_011ChdoixEnrvnvPayR3cLaK

{"type":"error","error":{"type":"not_found_error","message":"model: claude-haiku-9"},"request_id":"req_011ChdoixEnrvnvPayR3cLaK"}
```

There's `x-should-retry: false`. The server is telling us: asking again
won't help.

## The plan

1. **The error remembers the headers.** `claude.APIError` gets the
   `retry-after` wait and the `x-should-retry` hint, and a method
   `Retryable()` that answers "worth another try?". That's knowledge about
   the API, so it lives in the `claude` package.
2. **A sender that tries again.** A new type, `retrier`, wraps any
   `messageSender`. It sends; if the error is retryable, it waits and sends
   the same request again, a few times at most. How long to wait and how
   many times are our choices, not the API's, so this lives in `main`.
3. **The real clock, and wiring it in.** `main` wraps the client in a
   `retrier`. `run` and `chat` don't change at all.

## Step 1: The error remembers what the server said

`newAPIError` builds an `*APIError` from the status and the body. It
never sees the headers. So it takes one more parameter, the response's
headers. Go keeps those in an `http.Header`, and `header.Get("retry-after")`
returns that header's value, or `""` if there's no such header. Upper or
lower case in the name doesn't matter.

`APIError` gets two new fields:

- `RetryAfter time.Duration`: how long the API asked us to wait. A
  `time.Duration` is a length of time; `3 * time.Second` is three
  seconds. Zero means the API didn't say.
- `shouldRetry string`: the `x-should-retry` value, `"true"`, `"false"`,
  or `""`. It starts with a lowercase letter, so code outside the `claude`
  package can't see it. Nobody outside needs the raw text; they need the
  answer, which comes from `Retryable()`.

`retry-after` holds a whole number of seconds, as text: `"3"`.
`strconv.Atoi` turns text into an `int`: `strconv.Atoi("3")` gives `3`,
and an error if the text isn't a number (`""` included). Multiply by
`time.Second` to get a `time.Duration`. Since the `int` and the
`time.Duration` are different types, convert first:
`time.Duration(seconds) * time.Second`.

`Retryable()` needs a `switch`. Go's `switch` compares one value against
several cases and runs the first that matches; there's no fall-through
into the next case, so no `break`:

```go
switch answer {
case "yes":
	return true
case "no":
	return false
}
// neither: carry on here
```

A `switch` with nothing after the word `switch` checks each case as a
true-or-false condition instead, like a tidy `if`/`else if` chain. A
case may list several conditions separated by commas; any one of them
matches:

```go
switch {
case n == 1, n == 2, n >= 10:
	// n is 1, 2, or at least 10
}
```

`net/http` has names for status codes, so you can write
`http.StatusTooManyRequests` instead of `429`. There's no name for 529
(it isn't a standard HTTP code; Anthropic made it up), but "500 and up"
covers it.

> **Your turn.**
>
> 1. In `claude/error.go`, add the two fields to `APIError`:
>    `RetryAfter time.Duration` and `shouldRetry string`.
> 2. Add a method `func (e *APIError) Retryable() bool`. If `shouldRetry`
>    is `"true"` or `"false"`, return that. Otherwise return true for
>    408, 409, 429, and anything 500 or above; false for the rest.
> 3. Add a function `retryAfter(header http.Header) time.Duration` that
>    reads `retry-after` with `strconv.Atoi`. If that fails, or the number
>    is below zero, return `0`.
> 4. Change `newAPIError` to `newAPIError(status int, header http.Header,
>    body []byte)`, and fill in the two new fields on every path,
>    including the one where the body isn't JSON.

Run `make check` before touching `client.go`. You'll see:

```
/usr/local/go/bin/go vet ./...
# goagent/claude
claude/client.go:61:44: not enough arguments in call to newAPIError
	have (int, []byte)
	want (int, http.Header, []byte)
# goagent/claude
# [goagent/claude]
vet: claude/client.go:61:47: not enough arguments in call to newAPIError
	have (int, []byte)
	want (int, http.Header, []byte)
make: *** [Makefile:9: check] Error 1
```

That's your to-do list: one caller, in `Send`, still passes two
arguments. Pass `resp.Header` as the new middle one.

<details>
<summary>Show the solution</summary>

`claude/error.go`, the whole file:

```go
package claude

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// APIError is what Send returns when the API answers with a status other
// than 200 OK. Callers can read its fields, and ask Retryable, instead of
// picking apart an error string.
type APIError struct {
	StatusCode int    // the HTTP status, for example 401
	Type       string // the API's error type, for example "authentication_error"
	Message    string // the API's explanation
	RequestID  string // quote this if you ever ask Anthropic for help

	// RetryAfter is how long the API asked us to wait before trying
	// again (its retry-after header). Zero when it didn't say.
	RetryAfter time.Duration

	// shouldRetry is the API's own answer to "is this worth trying
	// again?" (its x-should-retry header): "true", "false", or "" when
	// it didn't say. Lowercase: only Retryable reads it.
	shouldRetry string
}

// Error makes *APIError satisfy Go's error interface.
func (e *APIError) Error() string {
	return fmt.Sprintf("API error %d %s: %s (request %s)",
		e.StatusCode, e.Type, e.Message, e.RequestID)
}

// Retryable says whether the same request might work if sent again later.
// The API's own answer wins. Without one, the status code decides: a busy
// or broken server is worth another try; a mistake in our request isn't.
func (e *APIError) Retryable() bool {
	switch e.shouldRetry {
	case "true":
		return true
	case "false":
		return false
	}
	switch {
	case e.StatusCode == http.StatusRequestTimeout, // 408: took too long
		e.StatusCode == http.StatusConflict,        // 409: clashed with something else
		e.StatusCode == http.StatusTooManyRequests, // 429: too fast, slow down
		e.StatusCode >= 500:                        // 500 and up: their side (529: overloaded)
		return true
	}
	return false
}

// newAPIError reads an error reply: the status, two headers, and a body like
//
//	{"type":"error","error":{"type":"...","message":"..."},"request_id":"..."}
//
// If the body isn't that shape (a proxy's HTML page, say), the raw body
// becomes the message, so nothing is lost.
func newAPIError(status int, header http.Header, body []byte) *APIError {
	apiErr := &APIError{
		StatusCode:  status,
		RetryAfter:  retryAfter(header),
		shouldRetry: header.Get("x-should-retry"),
	}

	var wire struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(body, &wire); err != nil || wire.Error.Type == "" {
		apiErr.Message = string(body)
		return apiErr
	}
	apiErr.Type = wire.Error.Type
	apiErr.Message = wire.Error.Message
	apiErr.RequestID = wire.RequestID
	return apiErr
}

// retryAfter reads the retry-after header: a whole number of seconds.
// A missing or unreadable header gives 0, meaning "the API didn't say".
func retryAfter(header http.Header) time.Duration {
	seconds, err := strconv.Atoi(header.Get("retry-after"))
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}
```

`newAPIError` now builds the error first, with the parts every path
shares, and fills in the body's parts after. Before, each `return` built
its own `APIError`; with two more fields, that would mean writing them
twice.

In `claude/client.go`, inside `Send`:

```go
	if resp.StatusCode != http.StatusOK {
		return nil, newAPIError(resp.StatusCode, resp.Header, raw)
	}
```

</details>

### Tests for the headers

Two tests. The first goes through the whole client: a fake server sends a
429 with `retry-after: 3`, and the `*APIError` that comes out must say 3
seconds and retryable. In a handler, set headers with
`w.Header().Set(name, value)`, and do it **before** `w.WriteHeader`:
`WriteHeader` sends the status line and the headers at once, and anything
set after that is ignored.

The second checks `Retryable` on its own, for many status codes. Eight
tests that differ only in their numbers would be eight copies of the same
code. Go's usual answer is a **table test**: a slice of rows, one per
case, and one loop that checks each row. `t.Run(name, func(t *testing.T)
{...})` runs the function as a small test of its own, named after the
row, so a failure tells you which row broke:

```go
tests := []struct {
	name string
	in   int
	want int
}{
	{"one", 1, 2},
	{"two", 2, 4},
}
for _, tt := range tests {
	t.Run(tt.name, func(t *testing.T) {
		assert.Equal(t, tt.want, double(tt.in))
	})
}
```

The table test goes in a new file, `claude/error_test.go`, in package
`claude`. Being in the same package lets it set the lowercase
`shouldRetry` field directly.

> **Your turn.**
>
> 1. In `claude/client_test.go`, add `TestSendReadsRetryHeaders`. Use
>    `fakeAPI` with a handler that sets `retry-after` to `"3"`, writes
>    status `http.StatusTooManyRequests`, and writes a `rate_limit_error`
>    body. Send any request. Check with `require.ErrorAs` that you got an
>    `*APIError`, then check `RetryAfter` is `3*time.Second` and
>    `Retryable()` is true.
> 2. Create `claude/error_test.go` with `TestRetryable`, a table test.
>    Each row: a name, an `APIError` value, and the answer you expect.
>    Cover 529, 429 and 500 (yes), 400 and 401 (no), a 404 with
>    `shouldRetry: "false"` (the real reply from above), a 500 with
>    `"false"`, and a 400 with `"true"`.

<details>
<summary>Show the solution</summary>

In `claude/client_test.go`, add `"time"` to the imports, and this test
at the end:

```go
func TestSendReadsRetryHeaders(t *testing.T) {
	client := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		// Headers must be set before WriteHeader sends the status line.
		w.Header().Set("retry-after", "3")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"type":"error","error":{"type":"rate_limit_error",` +
			`"message":"Too many requests"},"request_id":"req_2"}`))
	})

	_, err := client.Send(context.Background(), Request{})

	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, 3*time.Second, apiErr.RetryAfter)
	assert.True(t, apiErr.Retryable())
}
```

`claude/error_test.go`:

```go
package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRetryable(t *testing.T) {
	// One row per case: a name, the error, and the answer we expect.
	tests := []struct {
		name string
		err  APIError
		want bool
	}{
		{"overloaded", APIError{StatusCode: 529}, true},
		{"too many requests", APIError{StatusCode: 429}, true},
		{"server error", APIError{StatusCode: 500}, true},
		{"bad request", APIError{StatusCode: 400}, false},
		{"wrong key", APIError{StatusCode: 401}, false},
		{"API says no", APIError{StatusCode: 404, shouldRetry: "false"}, false},
		{"API says no, even to a 500", APIError{StatusCode: 500, shouldRetry: "false"}, false},
		{"API says yes, even to a 400", APIError{StatusCode: 400, shouldRetry: "true"}, true},
	}
	for _, tt := range tests {
		// t.Run makes each row its own small test, named after the row.
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.err.Retryable())
		})
	}
}
```

</details>

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.014s
ok  	goagent/claude	0.021s
```

`TestSendReturnsAPIError` from Chapter 2 still passes without a change.
It compares a whole `*APIError`, and its fake server sends neither
header, so the new fields are `0` and `""` on both sides.

To see each row of the table as its own test, run with `-v` ("verbose"):

```sh
go test -v -run 'TestRetryable|TestSendReads' ./claude
```

```
=== RUN   TestSendReadsRetryHeaders
--- PASS: TestSendReadsRetryHeaders (0.00s)
=== RUN   TestRetryable
=== RUN   TestRetryable/overloaded
=== RUN   TestRetryable/too_many_requests
=== RUN   TestRetryable/server_error
=== RUN   TestRetryable/bad_request
=== RUN   TestRetryable/wrong_key
=== RUN   TestRetryable/API_says_no
=== RUN   TestRetryable/API_says_no,_even_to_a_500
=== RUN   TestRetryable/API_says_yes,_even_to_a_400
--- PASS: TestRetryable (0.00s)
    --- PASS: TestRetryable/overloaded (0.00s)
    --- PASS: TestRetryable/too_many_requests (0.00s)
    --- PASS: TestRetryable/server_error (0.00s)
    --- PASS: TestRetryable/bad_request (0.00s)
    --- PASS: TestRetryable/wrong_key (0.00s)
    --- PASS: TestRetryable/API_says_no (0.00s)
    --- PASS: TestRetryable/API_says_no,_even_to_a_500 (0.00s)
    --- PASS: TestRetryable/API_says_yes,_even_to_a_400 (0.00s)
PASS
ok  	goagent/claude	0.015s
```

`-run` takes a pattern; `|` means "or". The spaces in row names became
`_`. To run one row on its own: `-run 'TestRetryable/wrong_key'`.

## Step 2: A sender that tries again

Where should retrying go? We could put a loop inside `claude.Client.Send`.
But `run` doesn't care *how* a reply arrives. It only needs something
with a `Send` method: that's the `messageSender` interface from Chapter 2.
So we write a new type that has a `Send` method too, and holds another
`messageSender` inside. Its `Send` calls the inner one, and if that fails
with a retryable error, calls it again.

The chain looks like this, with `run` at the top and the network at the
bottom. Each box only knows about the box right below it:

```text
 run(...)                    needs only "something with a Send method"
   │
   ▼
 retrier.Send                sends; if the error is retryable, waits and
   │                         sends the same request again
   ▼
 claude.Client.Send          one HTTP request to the API
   │
   ▼
 the API                     answers 200, or an error such as 529
```

From outside, it looks exactly like any other `messageSender`. `run`
gets one, and never knows retrying happens. A wrapper that looks like the
thing it wraps and adds one job on top is a common pattern. It's how
we'll add logging or limits later without touching the client.

### How long to wait

If the API says `retry-after: 3`, wait 3 seconds. The API knows best.

If it doesn't say, we pick. A fixed wait (always 1 second) is a poor
choice: if the API is busy for 10 seconds, we use up all our tries
early. So the wait doubles each time: 1 second, then 2, then 4, then 8.
Short when the busy moment is short, longer when it isn't. This is
called **backoff**.

One more thing. Picture a thousand programs hitting the same busy moment.
With identical waits, all thousand retry at exactly the same moment, 1
second later, and make the API busy again. So we add some randomness:
instead of 1 second, wait somewhere between half a second and 1 second.
The programs spread out. That randomness is called **jitter**.

`math/rand/v2` gives random numbers. `rand.N(n)` returns a random number
from 0 up to, but not including, `n`. It works for any whole-number type,
`time.Duration` included, so `rand.N(time.Second)` is a random wait
below one second. (Go writes that "any type" with type parameters; you
just call it.) Half of `backoff` plus a random part of the other half
gives a wait between half and all of `backoff`:

```go
pause := backoff/2 + rand.N(backoff/2)
```

#### The waits, try by try

Here is the whole retry plan from `retry.go` as one table. Each row is
one try. The wait column is what the retrier does after that try fails
with a 529 (and the API sent no `retry-after`):

```text
 try    what happens                     wait before the next try
 ─────  ───────────────────────────────  ──────────────────────────────
 1      sent: 529, busy                  between 0.5 and 1 second
 2      sent: 529, busy again            between 1 and 2 seconds
 3      sent: 529, busy again            between 2 and 4 seconds
 4      sent: 529, busy again            between 4 and 8 seconds
 5      sent: 529, busy again            none: gives up
```

Each wait is a random pick between half and all of the doubling number.
For example, when the doubling number is 4 seconds, the wait is 2
seconds plus a random 0 to 2 seconds. The code is
`pause := backoff/2 + rand.N(backoff/2)`.

If the API sends `retry-after: 3`, that number is the wait, and no
random pick is made.

### Faking the clock

A test that really waited 1, 2, 4 and 8 seconds would take 15 seconds.
And it couldn't check *how long* the code waited without timing it.

The fix is the same one we used for the network in Chapter 2: don't let
the code reach for the real thing itself. Hand it in. Go functions are
values, like numbers and strings, so a struct field can hold one:

```go
type retrier struct {
	wait func(ctx context.Context, d time.Duration) error
	// ...
}
```

`r.wait(ctx, 2*time.Second)` calls whatever function is stored there.
The real program stores a function that really sleeps (Step 3). A test
stores one that writes the wait down in a list and returns at once.

A method can go in that field too. With `clock := &waitRecorder{}`,
`clock.wait` (no brackets) is the method `wait`, already tied to
`clock`. Store it, and every call adds to `clock`'s list.

The same line of code runs in both places. Only the function in the
field is different:

```text
 r.wait(ctx, 3*time.Second)       the line in retrier.Send
   │
   ├── real program: the field holds sleep
   │      sleep waits 3 seconds for real
   │
   └── test: the field holds clock.wait
          clock.wait adds 3s to clock.waits, and returns at once
```

> **Your turn.** Create `retry.go` in package `main`.
>
> 1. Two constants: `maxTries = 5` (the first try plus up to four more)
>    and `firstWait = time.Second`.
> 2. A type `retrier` with three fields: `next messageSender` (who
>    really sends), `log io.Writer` (where to say "trying again"), and
>    `wait func(ctx context.Context, d time.Duration) error`.
> 3. A method `func (r *retrier) Send(ctx context.Context, req
>    claude.Request) (*claude.Response, error)`. In a loop that counts
>    tries from 1:
>    - Call `r.next.Send`. If there's no error, or the error isn't an
>      `*claude.APIError` (`errors.As`, from Chapter 2), or it isn't
>      `Retryable()`, return the reply and error as they are.
>    - If this was try number `maxTries`, give up: return
>      `fmt.Errorf("gave up after %d tries: %w", maxTries, err)`. The `%w`
>      keeps the API's error inside, so callers can still find it.
>    - The wait is `apiErr.RetryAfter`, or, if that's zero, the jittered
>      backoff from above. `backoff` starts at `firstWait` and doubles
>      after each wait.
>    - Write two lines to `r.log`: the error, then `goagent: trying again
>      in <wait> (try <n> of 5)`. Round the wait to tenths of a second
>      first, so it reads `600ms`, not `604.371182ms`: `pause.Round(100 *
>      time.Millisecond)`.
>    - Call `r.wait(ctx, pause)`. If it returns an error, return it.
>
> `for try := 1; ; try++ { ... }` is a loop with no end condition; the
> `return`s inside end it.

<details>
<summary>Show the solution</summary>

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"time"

	"goagent/claude"
)

// How hard the retrier tries before giving up.
const (
	maxTries  = 5           // 1 first try + up to 4 more
	firstWait = time.Second // the wait before the 2nd try; it doubles after that
)

// retrier is a messageSender that wraps another messageSender. When a
// request fails with an error the API calls temporary, it waits and
// sends the same request again. Everything else passes straight through.
type retrier struct {
	next messageSender // who really sends: the claude.Client, or a fake
	log  io.Writer     // where "trying again" notes go (stderr)

	// wait pauses for d, or stops early if ctx is cancelled. A field,
	// not a direct call to the clock, so tests can skip the waiting.
	wait func(ctx context.Context, d time.Duration) error
}

// Send has the same signature as messageSender's Send, so a *retrier can
// go anywhere a messageSender is wanted.
func (r *retrier) Send(ctx context.Context, req claude.Request) (*claude.Response, error) {
	backoff := firstWait
	for try := 1; ; try++ {
		reply, err := r.next.Send(ctx, req)

		// Done if it worked, or if trying again can't help.
		var apiErr *claude.APIError
		if err == nil || !errors.As(err, &apiErr) || !apiErr.Retryable() {
			return reply, err
		}
		if try == maxTries {
			return nil, fmt.Errorf("gave up after %d tries: %w", maxTries, err)
		}

		// The API's own wait wins. Otherwise wait somewhere between half
		// and all of backoff, so many clients don't all retry at once.
		pause := apiErr.RetryAfter
		if pause == 0 {
			pause = backoff/2 + rand.N(backoff/2)
		}
		fmt.Fprintf(r.log, "goagent: %v\ngoagent: trying again in %v (try %d of %d)\n",
			err, pause.Round(100*time.Millisecond), try+1, maxTries)

		if err := r.wait(ctx, pause); err != nil {
			return nil, err // cancelled while waiting
		}
		backoff *= 2 // wait longer each time: 1s, 2s, 4s, ...
	}
}
```

If your module path isn't `goagent`, the import is yours from Chapter 2
(for example `github.com/you/goagent/claude`).

</details>

Look at what the retrier sends: the same `req`, every time. `chat.ask`
built that request once, from its history, and it can't tell whether the
reply came on the first try or the fourth. The history stays correct
without `chat` knowing anything about retries.

### Tests for the retrier

Chapter 3's `fakeSender` already does what we need: it hands out
scripted answers in order, errors included, and records every request.
Script two `529`s and then a reply, and the retrier must come back with
the reply after three calls.

For the clock, the tests use a fake: a small type that writes down
every wait it's asked for, and never sleeps. Here's exactly what it is,
all in `retry_test.go`:

- A struct type `waitRecorder` with one field, `waits []time.Duration`.
  It starts as an empty list.
- A method on it, `func (w *waitRecorder) wait(ctx context.Context, d
  time.Duration) error`. Its body appends `d` to `w.waits` and returns
  `nil`. Its signature is **exactly the same** as the type of the
  retrier's `wait` field, `func(ctx context.Context, d time.Duration)
  error`. That's what lets it go in that field.

In a test, make a recorder, then put its method into the retrier's
`wait` field when you build the retrier:

```go
clock := &waitRecorder{}                                // empty list of waits
r := &retrier{next: sender, log: &log, wait: clock.wait} // wait field = clock's method
```

`clock.wait` has no brackets after it. You aren't calling the method on
that line, you're storing it in the field. Later, inside `Send`, the line
`r.wait(ctx, pause)` runs `clock.wait(ctx, pause)`, which appends `pause`
to `clock.waits` and returns at once. When `Send` has returned, the test
reads `clock.waits`: every wait the retrier asked for, in order. For
example, after one `retry-after: 3`, `clock.waits` is
`[]time.Duration{3 * time.Second}`.

Because of jitter, the first wait isn't exactly 1 second; it's
somewhere from 0.5 up to 1. So the test checks a range.
`assert.GreaterOrEqual(t, a, b)` checks `a >= b`, and `assert.Less(t, a,
b)` checks `a < b`. Both work on `time.Duration`. Two waits to check,
two lines each: a small helper `assertBetween(t, d, low, high)` keeps
it to one line each. In a helper, call `t.Helper()` first. Then a
failure is reported at the line in the test that called the helper, not
inside the helper, where every failure would point to the same line.

> **Your turn.** Create `retry_test.go` in package `main`, with:
>
> 1. A shared `overloaded` error: `&claude.APIError{StatusCode: 529,
>    Type: "overloaded_error", Message: "Overloaded", RequestID:
>    "req_1"}`. A package-level `var` works for this.
> 2. The `waitRecorder` type and its `wait` method, exactly as described
>    above.
> 3. A helper `func newTestRetrier(sender *fakeSender) (*retrier,
>    *waitRecorder, *bytes.Buffer)`. Inside it: make `clock :=
>    &waitRecorder{}` and `var log bytes.Buffer`, build `&retrier{next:
>    sender, log: &log, wait: clock.wait}`, and return the retrier,
>    `clock` and `&log`. Each test calls it once (`r, clock, log :=
>    newTestRetrier(sender)`), sends with `r`, and then checks
>    `clock.waits` and `log.String()`.
> 4. `assertBetween(t *testing.T, d, low, high time.Duration)`, as
>    described above.
> 5. Four tests:
>    - `TestRetrierTriesAgainWhenBusy`: `overloaded`, `overloaded`, then
>      a reply. Check the reply's text, three requests sent, the first
>      and last request equal, two waits in the right ranges (0.5–1s,
>      then 1–2s), and "trying again in" in the log.
>    - `TestRetrierWaitsAsLongAsTheAPIAsks`: a 429 with `RetryAfter: 3 *
>      time.Second`, then a reply. The waits must be exactly `3s`.
>    - `TestRetrierGivesUpAfterMaxTries`: `overloaded` five times. Check
>      the error's full text, that `overloaded` is still inside it
>      (`assert.ErrorIs`, below), five requests, four waits.
>    - `TestRetrierDoesNotRetryAMistake`: a 401. One request, no waits,
>      nothing logged, and the same error back.
>
> `assert.ErrorIs(t, err, target)` checks that `target` is `err` or is
> wrapped somewhere inside it with `%w`. It's the check `errors.Is`
> does. `for range maxTries { ... }` runs its body `maxTries` times.

<details>
<summary>Show the solution</summary>

```go
package main

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"goagent/claude"
)

// overloaded is the error the real API sends when it's too busy (529).
var overloaded = &claude.APIError{
	StatusCode: 529, Type: "overloaded_error", Message: "Overloaded", RequestID: "req_1",
}

// waitRecorder stands in for the clock: it writes down each wait it's
// asked for and returns at once, so the tests take no time.
type waitRecorder struct {
	waits []time.Duration
}

func (w *waitRecorder) wait(ctx context.Context, d time.Duration) error {
	w.waits = append(w.waits, d)
	return nil
}

// newTestRetrier wraps sender in a retrier that uses a fake clock and
// writes its notes to a buffer the test can read.
func newTestRetrier(sender *fakeSender) (*retrier, *waitRecorder, *bytes.Buffer) {
	clock := &waitRecorder{}
	var log bytes.Buffer
	return &retrier{next: sender, log: &log, wait: clock.wait}, clock, &log
}

// assertBetween checks that low <= d < high.
func assertBetween(t *testing.T, d, low, high time.Duration) {
	t.Helper() // report failures at the caller's line, not this one
	assert.GreaterOrEqual(t, d, low)
	assert.Less(t, d, high)
}

func TestRetrierTriesAgainWhenBusy(t *testing.T) {
	sender := &fakeSender{answers: []answer{
		{err: overloaded},
		{err: overloaded},
		{reply: textReply("Hello!")},
	}}
	r, clock, log := newTestRetrier(sender)

	reply, err := r.Send(context.Background(), claude.Request{Model: model})

	require.NoError(t, err)
	assert.Equal(t, "Hello!", reply.Text())
	assert.Len(t, sender.got, 3)                  // two busy answers, then a reply
	assert.Equal(t, sender.got[0], sender.got[2]) // the same request each time
	// The waits grow: about 1s, then about 2s, each cut by up to half at random.
	require.Len(t, clock.waits, 2)
	assertBetween(t, clock.waits[0], 500*time.Millisecond, time.Second)
	assertBetween(t, clock.waits[1], time.Second, 2*time.Second)
	assert.Contains(t, log.String(), "trying again in")
}

func TestRetrierWaitsAsLongAsTheAPIAsks(t *testing.T) {
	tooFast := &claude.APIError{StatusCode: 429, Type: "rate_limit_error", RetryAfter: 3 * time.Second}
	sender := &fakeSender{answers: []answer{
		{err: tooFast},
		{reply: textReply("Hello!")},
	}}
	r, clock, _ := newTestRetrier(sender)

	_, err := r.Send(context.Background(), claude.Request{})

	require.NoError(t, err)
	assert.Equal(t, []time.Duration{3 * time.Second}, clock.waits)
}

func TestRetrierGivesUpAfterMaxTries(t *testing.T) {
	sender := &fakeSender{}
	for range maxTries {
		sender.answers = append(sender.answers, answer{err: overloaded})
	}
	r, clock, _ := newTestRetrier(sender)

	_, err := r.Send(context.Background(), claude.Request{})

	assert.EqualError(t, err, "gave up after 5 tries: "+
		"API error 529 overloaded_error: Overloaded (request req_1)")
	assert.ErrorIs(t, err, overloaded) // the API's error is still inside
	assert.Len(t, sender.got, maxTries)
	assert.Len(t, clock.waits, maxTries-1) // no wait after the last try
}

func TestRetrierDoesNotRetryAMistake(t *testing.T) {
	wrongKey := &claude.APIError{StatusCode: 401, Type: "authentication_error"}
	sender := &fakeSender{answers: []answer{{err: wrongKey}}}
	r, clock, log := newTestRetrier(sender)

	_, err := r.Send(context.Background(), claude.Request{})

	assert.Equal(t, wrongKey, err) // passed through unchanged
	assert.Len(t, sender.got, 1)
	assert.Empty(t, clock.waits)
	assert.Empty(t, log.String())
}
```

`textReply` is the helper from Chapter 3's `main_test.go`. If yours has
another name, use that.

</details>

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.012s
ok  	goagent/claude	0.019s
```

Now break it on purpose, to see the range check do its job. In
`retry.go`, comment out the doubling:

```go
		// backoff *= 2 // wait longer each time: 1s, 2s, 4s, ...
```

```sh
go test -run TestRetrierTriesAgainWhenBusy .
```

```
--- FAIL: TestRetrierTriesAgainWhenBusy (0.00s)
    retry_test.go:63: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch04/retry_test.go:42
        	            				/home/rijojohn/goagent-book/.book/scratch/ch04/retry_test.go:63
        	Error:      	"704.615287ms" is not greater than or equal to "1s"
        	Test:       	TestRetrierTriesAgainWhenBusy
FAIL
FAIL	goagent	0.012s
FAIL
```

Without the doubling, the second wait was under a second again. Your
number will differ: it's random. Look at the first line, `retry_test.go:63`:
that's the second `assertBetween` call in the test, thanks to
`t.Helper()`. The trace below it also lists line 42, inside the helper,
for when you need it. Put the line back.

## Step 3: The real clock, and wiring it in

The retrier still needs a real `wait`: a function that sleeps for `d`.
`time.Sleep(d)` would do it, but it can't be stopped once it starts. In
Chapter 12, Ctrl-C will cancel the `ctx` that every call carries, and a
retrier halfway through an 8-second wait should stop right away.

Two things can end the wait, then: the time passes, or `ctx` is
cancelled. Go waits for "whichever comes first" with `select`. It needs
one more idea: a **channel**, a pipe that one part of a program sends
values into and another part receives them from. `<-ch` waits until a
value arrives on `ch`.

- `time.After(d)` returns a channel that receives one value once `d`
  has passed.
- `ctx.Done()` returns a channel that's closed when `ctx` is cancelled.
  Receiving from a closed channel doesn't wait at all.

`select` waits on several channels at once and runs the case of
whichever is ready first:

```go
select {
case <-time.After(d):
	// d passed first
case <-ctx.Done():
	// ctx was cancelled first; ctx.Err() says why
}
```

`ctx.Err()` returns `context.Canceled` after a cancel. For a test,
`context.WithCancel(parent)` gives a new context plus a `cancel` function
that cancels it:

```go
ctx, cancel := context.WithCancel(context.Background())
cancel() // ctx.Done() is now closed
```

> **Your turn.**
>
> 1. In `retry.go`, add `func sleep(ctx context.Context, d time.Duration)
>    error`. It returns `nil` once `d` has passed, or `ctx.Err()` if `ctx`
>    is cancelled first.
> 2. Add `func newRetrier(next messageSender, log io.Writer) *retrier`,
>    which fills in `sleep` as the `wait`. Put it after the `retrier`
>    type.
> 3. In `main.go`, wrap the client: `sender := newRetrier(client,
>    os.Stderr)`, and pass `sender` to `run` instead of `client`.
> 4. In `retry_test.go`, add `TestSleepStopsWhenCancelled`: cancel a
>    context, call `sleep(ctx, time.Hour)`, and check the error is
>    `context.Canceled` with `assert.ErrorIs`. If `sleep` ignored `ctx`,
>    this test would take an hour.
> 5. In `main_test.go`, add `TestRunSurvivesABusyAPI`, the test from the
>    start of the chapter. An `httptest` server counts calls in a
>    variable. On call 1 it writes status `529` and an `overloaded_error`
>    body; after that, a normal reply with the text `Hello!`. Build a
>    real `claude.NewClient` pointed at it, and wrap it: `sender :=
>    newRetrier(client, &stderr)`. `newRetrier` put the real `sleep` in
>    the `wait` field; overwrite that field with a recorder's method, so
>    the test doesn't sleep: `sender.wait = (&waitRecorder{}).wait`. Run `run` with the input `"Hi\n"`. Check: no
>    error, `"Hello!\n"` on stdout, 2 calls, and the 529 mentioned on
>    stderr.

<details>
<summary>Show the solution</summary>

In `retry.go`, after the `retrier` type:

```go
// newRetrier wraps next with the real clock.
func newRetrier(next messageSender, log io.Writer) *retrier {
	return &retrier{next: next, log: log, wait: sleep}
}
```

At the end of `retry.go`:

```go
// sleep waits for d to pass, or for ctx to be cancelled, whichever is first.
func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d): // the time passed
		return nil
	case <-ctx.Done(): // cancelled first (Chapter 12 wires up Ctrl-C)
		return ctx.Err()
	}
}
```

`retry.go` now reads, top to bottom: the constants, the `retrier` type,
`newRetrier`, `Send`, `sleep`.

In `main.go`, the end of `main`:

```go
	// main builds the real pieces and hands them to run.
	client := claude.NewClient(apiKey, claude.DefaultBaseURL,
		&http.Client{Timeout: 2 * time.Minute})
	// Wrap the client so busy moments are retried. run can't tell the
	// difference: both are messageSenders.
	sender := newRetrier(client, os.Stderr)
	if err := run(context.Background(), sender, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fail("%v", err)
	}
```

At the end of `retry_test.go`:

```go
func TestSleepStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancelled before we even start

	err := sleep(ctx, time.Hour) // would take an hour if it ignored ctx

	assert.ErrorIs(t, err, context.Canceled)
}
```

In `main_test.go`, add `"net/http"` and `"net/http/httptest"` to the
imports, and at the end:

```go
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

	err := run(context.Background(), sender, strings.NewReader("Hi\n"), &stdout, &stderr)

	assert.NoError(t, err)
	assert.Equal(t, "Hello!\n", stdout.String()) // one question, one answer
	assert.Equal(t, 2, calls)                    // busy once, then fine
	assert.Contains(t, stderr.String(), "API error 529 overloaded_error")
}
```

`http.HandlerFunc(...)` turns a plain function into a handler, the type
`httptest.NewServer` wants. In `claude`'s tests, `fakeAPI` did that for
us. `(&waitRecorder{}).wait` makes a recorder and takes its method in one
go; this test doesn't look at the waits afterwards.

</details>

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.013s
ok  	goagent/claude	0.013s
```

This test runs everything for real except the network and the clock: the
real `run`, the real `chat`, the real retrier, the real `claude.Client`
turning a 529 into an `*APIError` with `Retryable()` true. That's what
Chapter 3's promise meant by testing all this "without waiting for the
real API to be busy".

Now look at what *didn't* change in this chapter: `run`, `chat`, and
`claude.Client.Send` (apart from one argument). Retrying is new
behavior, and we added it as new code, a new type in a new file, around
code that already worked and was already tested. Adding behavior by
adding code, instead of rewriting code that works, is the
*open/closed* idea, the "O" in SOLID: open to new behavior, closed to
changes. It worked because `run` asks for a `messageSender`, the small
interface from Chapter 2, not for a `*claude.Client`. Anything with a
`Send` method fits, a wrapper included.

## Try it

```sh
make build
```

```sh
printf 'Capital of France?\n' | ./goagent
```

```
> Paris.
[stop: end_turn, tokens in: 52, out: 6]
> 
```

Nothing new to see: when the API isn't busy, the retrier passes the
reply straight through. Now a wrong key, which isn't worth retrying:

```sh
printf 'Hi\n' | ANTHROPIC_API_KEY=wrong ./goagent
```

```
> goagent: API error 401 authentication_error: invalid x-api-key (request req_011Chdp2md54cgWx9qj2GF6q)
> 
```

One error, at once, no "trying again". `Retryable()` said no to the 401.

You'll see a real retry when the API is busy, which you can't arrange.
To see what it will look like, add this line at the end of
`TestRunSurvivesABusyAPI`, which prints what goagent wrote to stderr:

```go
	t.Log("\n" + stderr.String())
```

```sh
go test -v -run TestRunSurvivesABusyAPI .
```

```
=== RUN   TestRunSurvivesABusyAPI
    main_test.go:125: 
        > goagent: API error 529 overloaded_error: Overloaded (request req_1)
        goagent: trying again in 600ms (try 2 of 5)
        [stop: end_turn, tokens in: 0, out: 0]
        > 
        
--- PASS: TestRunSurvivesABusyAPI (0.00s)
PASS
ok  	goagent	0.013s
```

The 529, the wait (yours will differ; it's random), and then the
answer, as if nothing happened. The token counts are 0 because the fake
reply has no `usage`. Remove the `t.Log` line again.

## What this chapter doesn't do

- **A dropped connection isn't retried.** If the network fails before
  any status arrives, `Send` returns a plain error, not an `*APIError`,
  and the retrier passes it through. Retrying those safely means telling
  them apart from errors that aren't temporary, such as a cancelled
  `ctx`. Anthropic's own libraries do retry them.
- **`retry-after` as a date isn't read.** HTTP also allows a date in
  that header. The Claude API sends whole seconds, so that's all we read.
- **A long `retry-after` is obeyed in full.** If the API says 60 seconds,
  goagent waits 60 seconds, and Ctrl-C kills the whole program rather
  than stopping just the wait. Chapter 12 fixes Ctrl-C.
- **Some 429s never get better.** When an account hits its monthly
  spending cap, the API answers 429 without `retry-after`, and retrying
  fails until the cap resets. goagent tries five times (up to about 15 seconds of waiting)
  and then gives up with the API's message.
- **We don't slow down before hitting the limit.** The
  `anthropic-ratelimit-` headers say how much room is left. A program
  sending many requests at once could read them and pace itself. goagent
  sends one at a time, so it rarely matters.

## Commit

```sh
make check
git add -A
git commit -m "Chapter 4: retry busy and rate-limited requests"
```

## What you should now be able to answer

**1. Why retry a 529 but not a 401?**

<details>
<summary>Answer</summary>

A 529 means the API is busy right now. The same request a little later
will probably work. A 401 means the key is wrong; sending the same
request again gets the same 401 every time, so retrying only wastes
time.

</details>

**2. What do `retry-after` and `x-should-retry` tell us, and which wins
over the status code?**

<details>
<summary>Answer</summary>

`retry-after` says how many seconds to wait before trying again.
`x-should-retry` is the server's own yes-or-no on whether trying again
can help. When `x-should-retry` is there, it wins over our status-code
rule. When `retry-after` is there, it wins over our own backoff.

</details>

**3. Why does the wait double each time, and why add randomness?**

<details>
<summary>Answer</summary>

Doubling keeps the first waits short, for a short busy moment, and
makes later ones long enough to outlast a long one, without using up
the tries early. Randomness spreads out many programs that hit the same
busy moment; with identical waits they'd all retry at the same instant
and make the API busy again.

</details>

**4. How do the retrier tests check the waits without waiting?**

<details>
<summary>Answer</summary>

The retrier doesn't call the clock itself. It calls whatever function
is in its `wait` field. The tests put a `waitRecorder`'s method there,
which writes each wait down and returns at once. The real program puts
`sleep` there.

</details>

**5. Why did `run` and `chat` not change at all?**

<details>
<summary>Answer</summary>

`run` asks for a `messageSender`, anything with a `Send` method. The
retrier has one, so `main` hands `run` the retrier instead of the client
and `run` can't tell. We added behavior by adding a new type around
working code, not by editing it: the open/closed idea.

</details>

**6. Why does `sleep` use `select` instead of `time.Sleep`?**

<details>
<summary>Answer</summary>

`time.Sleep` can't be stopped once it starts. `select` waits for
whichever comes first: the time passing, or the context being
cancelled. So a cancelled request stops waiting at once, which Chapter
12's Ctrl-C will need.

</details>

**7. The retrier sends the same request again. Why doesn't that confuse
the conversation history?**

<details>
<summary>Answer</summary>

`chat.ask` builds the request once from its history and gets back one
final result. Retries happen inside the retrier, below `chat`, so the
history only ever sees the reply that worked, or the final error, after
which `ask` takes the question back out as before.

</details>

## Next chapter

Ask goagent for a long answer and nothing happens for a while. Then the
whole answer appears at once:

```sh
time (printf 'Explain Go channels in about 300 words.\n' | ./goagent > /dev/null)
```

```
> [stop: end_turn, tokens in: 60, out: 708]
> 
( printf 'Explain Go channels in about 300 words.\n' | ./goagent > /dev/null;   0.04s user 0.02s system 1% cpu 4.206 total
```

Four seconds of silence for 708 tokens. Claude writes word by word, but
we wait for the last word before printing the first. In Chapter 5
goagent asks for the reply as a **stream**: the API sends it in small
pieces over one long HTTP response, in a simple text format called
server-sent events, and goagent prints each piece the moment it arrives.
We'll read that format by hand, line by line, with `bufio` again, and
build the same `claude.Response` from the pieces, so `chat` keeps
working as it is.
