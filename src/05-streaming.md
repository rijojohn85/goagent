# Chapter 5: Streaming

Ask goagent for a long answer and nothing happens for seconds. Then the
whole answer appears at once. Claude wrote it word by word, but goagent
waited for the last word before printing the first. In this chapter
goagent asks for the reply in pieces, and prints each piece the moment
it arrives.

New in this chapter: reading a reply that arrives in pieces over one HTTP
response, `strings.Cut`, maps holding any kind of value (`map[string]any`)
and getting a value back out of one (a type assertion), and a type whose
only job is to make one thing fit where another is expected.

## Where we are

1. ✓ **Talk to the model** (Chapters 1–2)
2. ▶ **Hold a conversation** (Chapters 3–5)
3. · Loop (Chapters 6–7)
4. · Tools (Chapters 8–11)
5. · Stay in control (Chapters 12–13)
6. · MCP (Chapters 14–18)

Here's the gap. Ask Chapter 4's goagent for about 300 words, and time
how long it takes until the first 60 characters appear on screen.
`head -c 60` prints the first 60 characters and stops, and `time` says
how long all of it took. The prompt and stats go to `/dev/null`, so only
the answer shows.

```sh
time (printf 'Explain Go channels in about 300 words.\n' | ./goagent 2>/dev/null | head -c 60; echo)
```

```
Go channels are typed conduits that let goroutines communica
( printf 'Explain Go channels in about 300 words.\n' | ./goagent 2> /dev/null)  0.03s user 0.02s system 1% cpu 4.656 total
```

The last number, `4.656 total`, is the one to read (bash prints the same
thing as `real 0m4.656s`). Four and a half seconds of nothing before the
first word. For a short answer you hardly notice. But from Chapter 7
goagent works on its own for many steps, and a screen that stays blank
the whole time looks exactly like a program that's stuck.

By the end of this chapter you can:

- read a stream of server-sent events by hand, line by line
- build the same `claude.Response` from the pieces that `Send` builds
  from one big reply, so nothing above the client changes
- print each piece of text the moment it arrives
- test a streamed reply with a fake server

## What a stream looks like

Add `"stream": true` to the request body and the API answers
differently. Here's a real one, with `curl -i` so you can see the
headers too:

```sh
curl -sS -i https://api.anthropic.com/v1/messages \
  -H "x-api-key: $ANTHROPIC_API_KEY" \
  -H "anthropic-version: 2026-10-21" \
  -H "content-type: application/json" \
  -d '{"model":"claude-haiku-5-5","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"Say hello in five words."}]}'
```

Most headers are cut out below, and so are 14 of the 18 pieces of text
in the middle (marked `...`). Everything else is exactly what came back:

```
HTTP/2 200 
content-type: text/event-stream; charset=utf-8
cache-control: no-cache

event: message_start
data: {"type":"message_start","message":{"model":"claude-haiku-5-5","id":"msg_011CheELYuszDtpFk8Y9j8nW","type":"message","role":"assistant","content":[],"container":null,"stop_reason":null,"stop_sequence":null,"stop_details":null,"usage":{"input_tokens":16,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0},"output_tokens":4,"service_tier":"standard","inference_geo":"global","speed":"standard"},"diagnostics":null}            }

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}               }

event: ping
data: {"type": "ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello there"} }

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":", friend."}             }

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" How are you?"}  }
...

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" are you doing?"}             }

event: content_block_stop
data: {"type":"content_block_stop","index":0         }

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null,"stop_details":null,"container":null},"usage":{"input_tokens":16,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":72,"output_tokens_details":{"thinking_tokens":0}}  }

event: message_stop
data: {"type":"message_stop"     }
```

(Claude miscounted its five words and fixed itself out loud. Streaming
shows that sort of thing as it happens.)

The status is still `200`, but the content type is now
`text/event-stream`, and the body isn't one JSON object any more. It's a
list of **events**, written in a format called **server-sent events**
(SSE): a simple text format for a server that keeps one response open
and sends things down it as they happen. Each event is a couple of
lines, then a blank line:

- `event: <name>` says which kind of event it is.
- `data: <text>` carries the event's content. For the Claude API, that's
  always one JSON object.
- A blank line ends the event.

The API's streaming docs list the kinds, in the order they come:

| Event | What it carries | What we do with it |
|---|---|---|
| `message_start` | The reply, with an empty `content` list: its `id`, `model`, input token count | Start the `Response` from it |
| `content_block_start` | A new block, with its `index` (0, 1, ...) and its fields empty, like `"text": ""` | Open a new block |
| `content_block_delta` | A piece to add to block `index`. A **delta** is a change: here, more text to put on the end | Add the piece; if it's text, print it |
| `content_block_stop` | Block `index` is finished | Add the finished block to the reply |
| `message_delta` | Why it stopped (`stop_reason`), and the output token count so far | Copy both into the reply |
| `message_stop` | The end | Note that the reply is whole |
| `ping` | Nothing. It keeps a quiet connection from looking dead | Skip it |
| `error` | Something went wrong partway through | Return an error |

The docs also say new kinds of events may be added later, and that
programs should skip kinds they don't know. Our code will.

Two more things to notice in the real output above. The JSON in some
`data:` lines ends with spaces, like `"text":""}               }`. JSON
allows spaces between its parts, and `json.Unmarshal` skips them, so this
costs us nothing. And the `output_tokens` in `message_delta` is a total
so far, not an amount to add: the docs say the counts there are
"cumulative".

### Thinking blocks in a stream

Chapter 3 met Claude's thinking blocks: Haiku 5.5 sometimes thinks before
it answers, and the API sends back a `thinking` block with an empty
`thinking` text and a `signature`, which has to come back to the API
unchanged in the next request. Here's how one arrives in a stream
(asked with a puzzle, which makes Haiku think every time; the signature
is cut short here, the real one is over 1,000 characters):

```
event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""} }

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":""}            }

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"CAQS3wUKEAgUGAI4AUIIdGhpbmtpbmcS..."}

event: content_block_stop
data: {"type":"content_block_stop","index":0  }
```

The block starts with every field empty. A `thinking_delta` adds to its
`thinking` field (here, nothing), and a `signature_delta` fills in its
`signature`. Each kind of delta names the field it adds to:

| Delta type | Its field | Adds to the block's |
|---|---|---|
| `text_delta` | `text` | `text` |
| `thinking_delta` | `thinking` | `thinking` |
| `signature_delta` | `signature` | `signature` |

There's a fourth kind, `input_json_delta`, for tool calls. We'll need it
in Chapter 6, when Claude starts asking for tools.

## The plan

1. **Read the events.** A function `readEvents` reads the stream line by
   line and hands out one event at a time: its name and its data. It
   knows the SSE format and nothing about Claude. It goes in the `claude`
   package, because only the client reads streams.
2. **Build the reply.** A new method, `Stream`, sends the request with
   `"stream": true`, and turns the events back into the same
   `*claude.Response` that `Send` returns. On the way, it calls a
   function you give it with each piece of text.
3. **Print as it arrives.** A small type in `main`, `streamer`, uses
   `Stream` and prints the text pieces to the terminal. It has a `Send`
   method, so it's a `messageSender`, and `main` hands it to `run` (inside
   the retrier) in place of the client. `chat` doesn't change at all, and
   `run` changes by one line.

## Step 1: Read the events

`readEvents` takes the stream and a function to call once per event:

```go
func readEvents(r io.Reader, handle func(name string, data []byte) error) error
```

`r` is where the stream comes from: the HTTP response body for real, a
`strings.Reader` in the test. `handle` is the caller's code for one
event. If `handle` returns an error, `readEvents` stops and returns that
error. At the end of the stream, it returns `nil` (or the error that
stopped the reading).

You've read lines with `bufio.Scanner` in Chapter 3. A stream is no
different: `lines := bufio.NewScanner(r)`, then `lines.Scan()` in a
loop, `lines.Text()` for each line, and `lines.Err()` at the end. The
difference is that a network stream's lines arrive slowly, so `Scan`
waits for each one. That's what we want: each event is handled the
moment its blank line arrives.

#### One stream, read line by line

Here is the test stream from the "Your turn" below. The left side is the
text the stream holds, one line per row. The right side is what
`readEvents` does with that line. A **field** is the word before the
first colon on a line, like `event` or `data`.

```text
 the stream, line by line            what readEvents does
 ──────────────────────────────────  ──────────────────────────────────────────
 event: ping                         field "event": name = "ping"
 data: {"type": "ping"}              field "data": one data line, the space dropped
 (blank line)                        the event has data: hand out ("ping", ...)
                                     then start the next event empty
 : a comment line, skipped           field is "": a comment, ignored
 event: message_stop                 field "event": name = "message_stop"
 data:{"type":"message_stop"}        field "data": no space here, and that's fine
 (blank line)                        hand out ("message_stop", ...), start empty
 event: half                         field "event": name = "half"
 data: never finished                field "data": one data line, kept for now
 (the stream ends here, no blank)    the event is dropped: never handed out
```

So only two events come out of this stream: `ping` and `message_stop`.
The "half" event never gets its blank line, so it's dropped.

#### The rules

The exact rules for each line come from the SSE standard (the WHATWG
HTML standard, section 9.2.6, "Interpreting an event stream"):

- **A blank line** ends the event. If the event had any `data`, hand it
  out. Then start the next event empty. An event with no data at all is
  skipped.
- **Any other line** is `field: value`. Split it at the **first** colon:
  the part before is the field name, the part after is the value. If the
  value starts with one space, drop that space. (`data:{"a":1}` without
  the space is allowed too.)
- Field `event`: the value is the event's name.
- Field `data`: the value is (part of) the event's data. An event may have
  several `data` lines; join them with a newline (`"\n"`). The Claude API
  always sends one, but joining costs one line of code.
- **A line starting with a colon** has an empty field name. The standard
  calls it a comment: skip it. Skip any other field name too.
- **The stream ends partway through an event** (no blank line after it):
  that event is dropped, not handed out.

Two small functions from `strings` do the splitting:

- `strings.Cut(s, sep)` splits `s` around the first `sep` and returns
  three things: the part before, the part after, and whether `sep` was
  found at all. `strings.Cut("data: hi", ":")` gives `"data"`, `" hi"`,
  `true`. With no colon, `strings.Cut("oops", ":")` gives `"oops"`, `""`,
  `false`.
- `strings.TrimPrefix(s, prefix)` returns `s` without `prefix` at the
  start, if it's there, and `s` unchanged if it isn't.
  `strings.TrimPrefix(" hi", " ")` gives `"hi"`.

And `strings.Join(parts, "\n")` puts a list of strings together with a
newline between each two. `[]byte(text)` turns the joined string into
the `[]byte` that `handle` takes.

> **Your turn.**
>
> 1. Create `claude/events.go` in package `claude`, with the function
>    `func readEvents(r io.Reader, handle func(name string, data []byte) error) error`.
>    Inside it, keep two variables for the event being read:
>    `var name string` and `var data []string` (one string per `data:`
>    line).
> 2. Loop with `lines.Scan()`. For a blank line: if `len(data) > 0`, call
>    `handle(name, []byte(strings.Join(data, "\n")))` and return its error
>    if it isn't `nil`; then set `name, data = "", nil`. For any other
>    line: `field, value, _ := strings.Cut(line, ":")`, drop one leading
>    space with `strings.TrimPrefix(value, " ")`, then a `switch field`
>    with `case "event":` setting `name = value`, and `case "data":`
>    doing `data = append(data, value)`.
> 3. After the loop, `return lines.Err()`.
> 4. Create `claude/events_test.go` with the test below. It feeds
>    `readEvents` a stream with a `ping`, a comment line, a `data:` line
>    without the space, and a last event that never finishes, and checks
>    that exactly two events come out.

The test uses a small struct, `event`, to keep each event `readEvents`
hands out, so the whole list can be checked in one `assert.Equal`. Type
it in as it is:

```go
// event is one event readEvents handed out, kept for checking.
type event struct {
	name string
	data string
}

func TestReadEvents(t *testing.T) {
	stream := "event: ping\n" +
		"data: {\"type\": \"ping\"}\n" +
		"\n" +
		": a comment line, skipped\n" +
		"event: message_stop\n" +
		"data:{\"type\":\"message_stop\"}\n" + // no space after the colon
		"\n" +
		"event: half\n" +
		"data: never finished\n" // no blank line: the stream broke off

	var got []event
	err := readEvents(strings.NewReader(stream), func(name string, data []byte) error {
		got = append(got, event{name, string(data)})
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, []event{
		{"ping", `{"type": "ping"}`},
		{"message_stop", `{"type":"message_stop"}`},
	}, got)
}
```

(It goes under `package claude` and an `import` block with `strings`,
`testing`, testify's `assert` and `require`.)

<details>
<summary>Show the solution</summary>

`claude/events.go`:

```go
package claude

import (
	"bufio"
	"io"
	"strings"
)

// readEvents reads a stream of server-sent events from r and calls handle
// once per event, with the event's name and its data. It stops at the end
// of the stream, or at the first error handle returns.
//
// The format, one field per line, a blank line after each event:
//
//	event: content_block_delta
//	data: {"type":"content_block_delta", ...}
func readEvents(r io.Reader, handle func(name string, data []byte) error) error {
	lines := bufio.NewScanner(r)
	var name string   // the event's name, from its "event:" line
	var data []string // its "data:" lines; usually just one

	for lines.Scan() {
		line := lines.Text()
		if line == "" { // a blank line ends the event
			if len(data) > 0 { // an event without data is skipped
				if err := handle(name, []byte(strings.Join(data, "\n"))); err != nil {
					return err
				}
			}
			name, data = "", nil // start the next event empty
			continue
		}

		// "field: value": split at the first colon, drop one space after it.
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			data = append(data, value)
		}
		// Any other field is skipped, and so is a line starting with ":"
		// (its field is ""): the format uses those as comments.
	}
	return lines.Err() // nil when the stream simply ended
}
```

</details>

Run just this test:

```sh
go test ./claude/ -run TestReadEvents -v
```

```
=== RUN   TestReadEvents
--- PASS: TestReadEvents (0.00s)
PASS
ok  	goagent/claude	0.008s
```

Then the whole check:

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.013s
ok  	goagent/claude	0.019s
```

## Step 2: Build the reply

### First, one place that sends

`Stream` has to do what the first half of `Send` does: encode the
request, build the HTTP request, set the three headers, send it, and turn
any status other than 200 into an `*APIError`. Only what comes after is
different: `Send` reads the whole body as one JSON object, `Stream`
reads it as events.

Copying that first half into `Stream` would mean two copies of the
headers and the error handling, and the day the API version changes,
two places to fix. So before writing `Stream`, move that half into its
own method, `post`, and have `Send` call it. That's DRY ("don't repeat
yourself"): one piece of knowledge, written in one place.

```go
func (c *Client) post(ctx context.Context, req Request) (*http.Response, error)
```

`post` returns the `*http.Response` with its body **not read yet**,
because only the caller knows how to read it. So it can't
`defer resp.Body.Close()` itself: that would close the body as `post`
returns, before anyone reads it. The rule: whoever reads the body closes
it. On a 200, the caller reads it, so the caller closes it. On any other
status, `post` reads the error body itself to build the `*APIError`, so
`post` closes it.

#### Who reads the body, and who closes it

A **response body** is the part of the HTTP reply after the headers: the
text the server sends. It can be read only once, and it should always be
closed when we're done. The picture shows the two ways `post` can end:

```text
 Send or Stream calls post(ctx, req)
        │
        ▼
 post: build the request, send it, check the status
        │
        ├── 200 OK ──► post returns resp, body NOT read yet
        │                Send:   defer resp.Body.Close(), then
        │                        io.ReadAll(resp.Body)
        │                Stream: defer resp.Body.Close(), then
        │                        readReply(resp.Body, ...)
        │              The caller reads it, so the caller closes it.
        │
        └── any other status ──► post: defer resp.Body.Close()
                                 io.ReadAll(body) builds the *APIError
                                 post returns nil, *APIError
                                 post read it, so post closes it.
```

Both `Send` and `Stream` start with the same call to `post`, so the
headers and the error handling live in one place.

> **Your turn.**
>
> 1. In `claude/client.go`, add `post` with the signature above. Move
>    into it everything in `Send` from `json.Marshal(req)` down to the
>    status check. On a status other than `http.StatusOK`: `defer
>    resp.Body.Close()`, read the body with `io.ReadAll`, and return
>    `nil, newAPIError(resp.StatusCode, resp.Header, raw)`. On 200,
>    return `resp, nil` without closing anything.
> 2. `Send` now starts with `resp, err := c.post(ctx, req)`, returns the
>    error if there is one, then `defer resp.Body.Close()`, and keeps its
>    `io.ReadAll` and `json.Unmarshal` as they were.

Nothing new should happen: same behavior, different shape. The tests for
`Send` from Chapters 2 and 4 say whether that's true. They didn't
change, and they still pass:

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.014s
ok  	goagent/claude	0.018s
```

```sh
go test ./claude/ -run TestSend -v
```

```
--- PASS: TestSendReturnsReply (0.00s)
--- PASS: TestSendReturnsAPIError (0.00s)
--- PASS: TestSendReadsRetryHeaders (0.00s)
ok  	goagent/claude	0.018s
```

(`-v` with `grep` trimmed to the result lines; yours prints `=== RUN`
lines too.)

### Building the reply: what we want

`Send` gets the whole reply as one JSON object. `Stream` gets the same
reply as a list of events. Our job in the rest of this step is to turn
that list of events back into the same `Response` that `Send` returns.

Here is the goal, with a real (shortened) reply. On the left is what the
API sends. On the right is what we want to get out of it:

```text
 IN: the events, one after another           OUT: one Response
 ─────────────────────────────────────────   ───────────────────────────────
 message_start        id msg_1, 91 tokens in  ID:         "msg_1"
 content_block_start  index 0, thinking       Content[0]: thinking block,
 content_block_delta  index 0, thinking ""                signature "CAQS3wUK"
 content_block_delta  index 0, sig "CAQS3wUK" Content[1]: text block,
 content_block_stop   index 0                             "The ball costs $0.05."
 content_block_start  index 1, text           StopReason: "end_turn"
 content_block_delta  index 1, "The ball"     Usage:      91 in, 129 out
 content_block_delta  index 1, " costs $0.05."
 content_block_stop   index 1                 and, while it runs, onText is
 message_delta        end_turn, 129 out       called twice: "The ball", then
 message_stop                                 " costs $0.05."
```

That's a lot for one function. So we build it from small pieces, each
one with its own test. We start with the smallest piece and work up:

```text
 Stream(ctx, req, onText)               Part 6: ask the API for a stream
   └─ readReply(body, onText)           Part 5: read every event, return the Response
        └─ readEvents(body, b.handle)   (you wrote this in Step 1)
             └─ b.handle(name, data)    Part 3: the block events
                  │                     Part 4: the message events
                  ├─ addTo(...)         Part 1: add a piece of text to a block
                  └─ finishBlock(...)   Part 2: turn a finished block into a ContentBlock
```

Every part goes the same way:

1. Read what the piece does, with a small example of what goes in and
   what comes out.
2. Type in the test. Run it. **It fails**, because the code isn't there
   yet. That's expected: the test tells you what "done" looks like.
3. Write the code. Run the test again. It passes.

All the code goes in a new file, `claude/stream.go`, and all the tests
in a new file, `claude/stream_test.go`. Both start with `package claude`.

#### A reminder: how one block arrives

Before the parts, one idea that every part uses. Each block of the reply
comes in three kinds of event: **start**, then any number of **deltas**
(a delta is a small piece), then **stop**. Here is the text block from
the example, with the block as it looks after each event:

```text
 event                         the block so far
 ────────────────────────────  ─────────────────────────────────────────
 content_block_start  index 1  {"type":"text", "text":""}
                                                    ▲ empty for now
 content_block_delta  index 1  {"type":"text", "text":"The ball"}
   text_delta "The ball"                            ▲ piece added at the end
 content_block_delta  index 1  {"type":"text", "text":"The ball costs $0.05."}
   text_delta " costs $0.05."                                ▲ and another
 content_block_stop   index 1  finished: becomes reply.Content[1]
```

1. **Start**: the block arrives with its fields **empty**.
2. **Delta**: each delta says "add this piece to the end of field X".
3. **Stop**: the block is finished, and goes into the reply.

The `index` says **which** block an event is about. Index 0 is the first
block of the reply, index 1 the second, and so on.

A thinking block works the same way. Only the field names are different:
`thinking_delta` adds to the `"thinking"` field, and `signature_delta`
adds to the `"signature"` field.

### Part 1: `addTo`, add a piece to a block

**Where it fits:** a delta arrives. Its piece of text must go on the end
of one field of the half-built block.

**Where a half-built block lives.** We need somewhere to keep a block
while its deltas arrive. Could it be a `ContentBlock`? No: `ContentBlock`
only has `Type` and `Text`. It has no `Thinking` or `Signature` field, so
a `signature_delta` would have nowhere to go. And next chapter adds tool
blocks, with yet more fields.

What we want is a container that holds **any** field name with **any**
value, like the JSON object itself. In Go, that's a **map**:

```go
map[string]any // keys are field names; values can be of any type
```

`any` means "a value of any type at all". The JSON object from
`content_block_start` and the map hold the same things:

```text
 JSON from content_block_start            map[string]any in Go
 ─────────────────────────────            ───────────────────────────
 {                                         key          value (type any)
   "type":      "thinking",       ──►      "type"       "thinking"
   "thinking":  "",               ──►      "thinking"   ""
   "signature": ""                ──►      "signature"  ""
 }
```

**What `addTo` does**, with an example:

```text
 IN:  block {"type":"text", "text":"The ball"}, field "text", piece " costs $0.05."
 OUT: block {"type":"text", "text":"The ball costs $0.05."}
```

It changes the map it's given, and returns nothing. A map in Go is
shared, not copied, when you pass it to a function, so the caller sees
the change.

```go
// addTo adds piece to the end of the text in block[field].
func addTo(block map[string]any, field, piece string)
```

**The test.** Two cases: adding to a field that's there, and adding to a
field that isn't there yet (that one must start from `""`).

> **Your turn.** Create `claude/stream_test.go` with this:

```go
package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAddTo(t *testing.T) {
	block := map[string]any{"type": "text", "text": ""} // as content_block_start sends it

	addTo(block, "text", "The ball")
	addTo(block, "text", " costs $0.05.")

	assert.Equal(t, map[string]any{"type": "text", "text": "The ball costs $0.05."}, block)
}

func TestAddToAFieldThatIsNotThereYet(t *testing.T) {
	block := map[string]any{"type": "thinking"} // no "signature" key at all

	addTo(block, "signature", "CAQS3wUK")

	assert.Equal(t, "CAQS3wUK", block["signature"]) // started from ""
}
```

Run it:

```sh
go test ./claude/ -run TestAddTo
```

```
# goagent/claude [goagent/claude.test]
claude/stream_test.go:12:2: undefined: addTo
claude/stream_test.go:13:2: undefined: addTo
claude/stream_test.go:21:2: undefined: addTo
FAIL	goagent/claude [build failed]
FAIL
```

`undefined: addTo` means the function doesn't exist yet. The test fails
before it even runs. That's the failure we expect.

**How to write it.** To add a piece, we need the text that's in the
field now. But `block["text"]` has type `any`, and Go won't let you add
strings to an `any`: you have to say which type you expect. That's a
**type assertion**, `value.(string)`. Written with two results, it never
crashes:

```go
text, ok := block["signature"].(string)
```

| What's in `block["signature"]` | `text` | `ok` |
|---|---|---|
| a string, like `"CAQS"` | `"CAQS"` | `true` |
| nothing: the field isn't there | `""` | `false` |
| something else, like the number `3` | `""` | `false` |

Look at the middle row. If the field isn't there yet, we get `""`, which
is exactly the right place to start adding pieces. So we don't need `ok`,
and we can drop it with `_`.

> **Your turn.** Create `claude/stream.go`, starting with
> `package claude`. Add `addTo` with the signature above. It's two lines:
>
> 1. Read what's in the field: `text, _ := block[field].(string)`.
> 2. Store it back with the piece on the end: `block[field] = text + piece`.

<details>
<summary>Show the solution</summary>

`claude/stream.go`:

```go
package claude

// addTo adds piece to the end of the text in block[field].
func addTo(block map[string]any, field, piece string) {
	text, _ := block[field].(string) // "" if the field isn't there yet
	block[field] = text + piece
}
```

</details>

Run the test again:

```sh
go test ./claude/ -run TestAddTo -v
```

```
=== RUN   TestAddTo
--- PASS: TestAddTo (0.00s)
=== RUN   TestAddToAFieldThatIsNotThereYet
--- PASS: TestAddToAFieldThatIsNotThereYet (0.00s)
PASS
ok  	goagent/claude	0.003s
```

### Part 2: `finishBlock`, turn a finished block into a `ContentBlock`

**Where it fits:** `content_block_stop` arrives. The block (a map) is
finished. But `reply.Content` is a `[]ContentBlock`, not a list of maps.
So we need to turn the map into a `ContentBlock`.

**What `finishBlock` does**, with an example:

```text
 IN:  map {"type":"thinking", "thinking":"", "signature":"CAQS3wUK"}
 OUT: a ContentBlock with Type "thinking", that still sends
      {"type":"thinking","thinking":"","signature":"CAQS3wUK"} back to the API
```

The second half of OUT is the important part. Remember Chapter 3: the
API wants each thinking block back **exactly** as it sent it, signature
included, or it answers with a 400.

```go
// finishBlock turns a finished block from the stream into a ContentBlock.
func finishBlock(block map[string]any) (ContentBlock, error)
```

**The test.** It checks both halves: the `Type`, and the JSON the block
turns into when it goes back to the API.

> **Your turn.** In `claude/stream_test.go`, add `"encoding/json"` and
> `"github.com/stretchr/testify/require"` to the imports, and add this
> test at the end:

```go
func TestFinishBlockKeepsEveryField(t *testing.T) {
	block := map[string]any{"type": "thinking", "thinking": "", "signature": "CAQS3wUK"}

	finished, err := finishBlock(block)

	require.NoError(t, err)
	assert.Equal(t, "thinking", finished.Type)
	sent, err := json.Marshal(finished) // as it will go back to the API
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"thinking","thinking":"","signature":"CAQS3wUK"}`, string(sent))
}
```

`assert.JSONEq(t, want, got)` compares two JSON strings by meaning, not
byte by byte, so the order of the fields doesn't matter.

```sh
go test ./claude/ -run TestFinishBlock
```

```
# goagent/claude [goagent/claude.test]
claude/stream_test.go:31:19: undefined: finishBlock
FAIL	goagent/claude [build failed]
FAIL
```

Again: the function doesn't exist yet.

**The easy way doesn't work.** The first idea is to copy the two fields
`ContentBlock` has:

```go
// finishBlock, done by hand: copies the two fields ContentBlock has.
func finishBlock(block map[string]any) (ContentBlock, error) {
	typ, _ := block["type"].(string)
	text, _ := block["text"].(string)
	return ContentBlock{Type: typ, Text: text}, nil
}
```

Here's what the test says about it:

```
--- FAIL: TestFinishBlockKeepsEveryField (0.00s)
    stream_test.go:37: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s2w/claude/stream_test.go:37
        	Error:      	Not equal: 
        	            	expected: map[string]interface {}{"signature":"CAQS3wUK", "thinking":"", "type":"thinking"}
        	            	actual  : map[string]interface {}{"type":"thinking"}
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1,4 +1,2 @@
        	            	-(map[string]interface {}) (len=3) {
        	            	- (string) (len=9) "signature": (string) (len=8) "CAQS3wUK",
        	            	- (string) (len=8) "thinking": (string) "",
        	            	+(map[string]interface {}) (len=1) {
        	            	  (string) (len=4) "type": (string) (len=8) "thinking"
        	Test:       	TestFinishBlockKeepsEveryField
FAIL
FAIL	goagent/claude	0.003s
FAIL
```

Look at `actual`: only `"type"` is left. The signature is gone, because
`ContentBlock` has no field to hold it. This block would get a 400 from
the API on the next turn.

**The way that works.** We already have code that turns JSON into a
`ContentBlock` and keeps **every** field: the `UnmarshalJSON` from
Chapter 3. It saves the block's exact bytes in the `raw` field, and
`MarshalJSON` sends those bytes back. It's what `Send` uses for every
block of a whole reply.

But `UnmarshalJSON` takes JSON, and we have a map. So we turn the map
**back into JSON** first, then decode that JSON like any other block:

```text
 the finished map                  json.Marshal(block)
 ┌──────────────────────────────┐        │
 │ "type"      → "thinking"     │        ▼
 │ "thinking"  → ""             │  {"signature":"CAQS3wUK","thinking":"","type":"thinking"}
 │ "signature" → "CAQS3wUK"     │        │
 └──────────────────────────────┘        │  json.Unmarshal(raw, &finished)
                                         ▼
                        ContentBlock{
                            Type: "thinking",
                            Text: "",
                            raw:  {"signature":"CAQS3wUK","thinking":"","type":"thinking"},
                        }
```

Look at `raw`: it holds **every** field, `signature` included. So the
signature goes back to the API.

One small difference: the fields come out in a different order.
`json.Marshal` always sorts a map's keys, so we get `signature`,
`thinking`, `type`. JSON doesn't care about the order of fields, and, as
you'll see in "Try it", neither does the API.

> **Your turn.** In `claude/stream.go`, add `"encoding/json"` and `"fmt"`
> to the imports, and add `finishBlock` with the signature above:
>
> 1. `raw, err := json.Marshal(block)`. On an error, return
>    `ContentBlock{}` and `fmt.Errorf("encoding block: %w", err)`.
> 2. `var finished ContentBlock`, then `json.Unmarshal(raw, &finished)`.
>    On an error, return `ContentBlock{}` and
>    `fmt.Errorf("decoding block: %w", err)`.
> 3. `return finished, nil`.

<details>
<summary>Show the solution</summary>

Add to `claude/stream.go`:

```go
// finishBlock turns a finished block from the stream into a ContentBlock.
// It goes through JSON on purpose: ContentBlock's UnmarshalJSON keeps the
// block's exact bytes, so fields it has no Go field for (like "signature")
// still go back to the API.
func finishBlock(block map[string]any) (ContentBlock, error) {
	raw, err := json.Marshal(block) // the map, as JSON again
	if err != nil {
		return ContentBlock{}, fmt.Errorf("encoding block: %w", err)
	}
	var finished ContentBlock
	if err := json.Unmarshal(raw, &finished); err != nil {
		return ContentBlock{}, fmt.Errorf("decoding block: %w", err)
	}
	return finished, nil
}
```

The top of the file is now:

```go
package claude

import (
	"encoding/json"
	"fmt"
)
```

</details>

```sh
go test ./claude/ -run TestFinishBlock -v
```

```
=== RUN   TestFinishBlockKeepsEveryField
--- PASS: TestFinishBlockKeepsEveryField (0.00s)
PASS
ok  	goagent/claude	0.003s
```

### Part 3: the reply builder, block events

**Where it fits:** `readEvents` from Step 1 hands out one event at a
time. Something has to take each event and build the reply. That's the
reply builder. In this part it learns the three block events: start,
delta, stop. It uses `addTo` for each delta and `finishBlock` for each
stop.

**What it does**, with an example. Four events go in, one at a time:

```text
 event                          open (half-built blocks)       reply.Content    onText called with
 ─────────────────────────────  ─────────────────────────────  ───────────────  ──────────────────
 content_block_start  index 0   0: {"type":"text","text":""}   (empty)
 content_block_delta  index 0   0: text "The ball"             (empty)          "The ball"
   text_delta "The ball"
 content_block_delta  index 0   0: text "The ball costs $0.05." (empty)         " costs $0.05."
   text_delta " costs $0.05."
 content_block_stop   index 0   (empty)                        [text block]
```

A block moves from left to right: it starts in `open`, is filled in
there, and moves to `reply.Content` when it stops. And every text piece
goes to `onText` the moment it arrives. That one call is the whole point
of this chapter: it's what prints the words as they come.

**The struct.** The builder keeps what it has built so far:

```go
// replyBuilder puts a reply together, one event at a time.
type replyBuilder struct {
	onText func(text string) // called with each piece of text as it arrives

	reply Response               // the reply so far
	done  bool                   // message_stop arrived: the reply is whole
	open  map[int]map[string]any // blocks still being filled in, by their index
}
```

`open` maps each block's `index` to its half-built block (the map from
Part 1). It's a map, not a slice, so a delta for a block that never
started is easy to notice: `block, ok := b.open[e.Index]` gives
`ok == false`. When a block stops, `delete(b.open, e.Index)` takes it
out.

(`done` is for Part 4. Add it now so the struct is whole.)

A map has to be made with `map[int]map[string]any{}` before you can add
keys to it. Go can't add keys to a `nil` map. So a small function makes
the builder ready to use:

```go
// newReplyBuilder makes an empty builder.
func newReplyBuilder(onText func(text string)) *replyBuilder
```

**The method.** The builder has one method, `handle`. It has exactly the
signature `readEvents` wants for its second argument:

```go
// handle takes one event: its name, and its data (a JSON object).
func (b *replyBuilder) handle(name string, data []byte) error
```

Inside, a `switch name` with one `case` per event kind. Each case decodes
`data` into a small struct that has only the fields that case needs,
like `newAPIError`'s `wire` struct in Chapter 2. For example,
`content_block_stop` needs only the index:

```go
var e struct {
	Index int `json:"index"`
}
if err := json.Unmarshal(data, &e); err != nil {
	return fmt.Errorf("decoding %s: %w", name, err)
}
```

After the `switch`, `return nil`. So any event kind the `switch` doesn't
list (like `ping`) is skipped. That's on purpose: the API may add new
event kinds, and an old goagent shouldn't break on them.

**The tests.** The tests call `b.handle` directly, one event at a time.
A small helper, `feed`, saves typing: it calls `handle` and stops the
test if `handle` returns an error. (`t.Helper()` makes a failure point
at the line that called `feed`, not at a line inside it.)

The first test is the four events from the table above. The second
checks that a delta for a block that never started is an error, and not
silently thrown away.

> **Your turn.** Add this to the end of `claude/stream_test.go`:

```go
// feed gives b one event, and stops the test if handle returns an error.
func feed(t *testing.T, b *replyBuilder, name, data string) {
	t.Helper()
	require.NoError(t, b.handle(name, []byte(data)))
}

func TestBuilderBuildsABlock(t *testing.T) {
	var pieces []string // every piece of text onText was given, in order
	b := newReplyBuilder(func(text string) { pieces = append(pieces, text) })

	feed(t, b, "content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
	feed(t, b, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"The ball"}}`)
	feed(t, b, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" costs $0.05."}}`)
	feed(t, b, "content_block_stop", `{"type":"content_block_stop","index":0}`)

	assert.Equal(t, []string{"The ball", " costs $0.05."}, pieces) // shown as they came
	assert.Equal(t, "The ball costs $0.05.", b.reply.Text())       // and kept in the reply
	assert.Empty(t, b.open)                                        // nothing left half-built
}

func TestBuilderRejectsAPieceForNoBlock(t *testing.T) {
	b := newReplyBuilder(func(string) {})

	// A delta for block 3, but no content_block_start for block 3 came first.
	err := b.handle("content_block_delta", []byte(`{"type":"content_block_delta","index":3,"delta":{"type":"text_delta","text":"Hi"}}`))

	assert.EqualError(t, err, "content_block_delta for block 3, which isn't open")
}
```

```sh
go test ./claude/ -run TestBuilder
```

```
# goagent/claude [goagent/claude.test]
claude/stream_test.go:41:28: undefined: replyBuilder
claude/stream_test.go:48:7: undefined: newReplyBuilder
claude/stream_test.go:61:7: undefined: newReplyBuilder
FAIL	goagent/claude [build failed]
FAIL
```

The builder doesn't exist yet. Now write it. Each `case` follows the
three steps of a block: start, delta, stop.

> **Your turn.** In `claude/stream.go`:
>
> 1. Add the `replyBuilder` struct above.
> 2. Add `newReplyBuilder`. It's one line:
>    `return &replyBuilder{onText: onText, open: map[int]map[string]any{}}`.
> 3. Add `handle` with the signature above: a `switch name` with these
>    three cases, then `return nil` after the `switch`.
>    - `case "content_block_start":` decode into a struct with
>      `` Index int `json:"index"` `` and
>      `` Block map[string]any `json:"content_block"` ``. Then
>      `b.open[e.Index] = e.Block`.
>    - `case "content_block_delta":` decode into a struct with
>      `` Index int `json:"index"` `` and a `Delta` struct
>      (`` `json:"delta"` ``) that has four string fields: `Type`,
>      `Text`, `Thinking`, `Signature` (tags `type`, `text`, `thinking`,
>      `signature`). Only one of the last three is filled in, depending
>      on `Type`. Look the block up with `block, ok := b.open[e.Index]`.
>      If `!ok`, return
>      `fmt.Errorf("%s for block %d, which isn't open", name, e.Index)`.
>      Then `switch e.Delta.Type`:
>      - `"text_delta"`: `addTo(block, "text", e.Delta.Text)`, then
>        `b.onText(e.Delta.Text)`.
>      - `"thinking_delta"`: `addTo(block, "thinking", e.Delta.Thinking)`.
>      - `"signature_delta"`: `addTo(block, "signature", e.Delta.Signature)`.
>    - `case "content_block_stop":` decode the `Index` (the code shown
>      above). Look the block up, and return the same "isn't open" error
>      if it's missing. Then `delete(b.open, e.Index)`,
>      `finished, err := finishBlock(block)` (on an error, return
>      `fmt.Errorf("block %d: %w", e.Index, err)`), and
>      `b.reply.Content = append(b.reply.Content, finished)`.

<details>
<summary>Show the solution</summary>

Add to `claude/stream.go`:

```go
// replyBuilder puts a reply together, one event at a time.
type replyBuilder struct {
	onText func(text string) // called with each piece of text as it arrives

	reply Response               // the reply so far
	done  bool                   // message_stop arrived: the reply is whole
	open  map[int]map[string]any // blocks still being filled in, by their index
}

// newReplyBuilder makes an empty builder. The open map must be made here:
// Go can't add keys to a nil map.
func newReplyBuilder(onText func(text string)) *replyBuilder {
	return &replyBuilder{onText: onText, open: map[int]map[string]any{}}
}

// handle takes one event. Its name says which kind it is, and its data is
// a JSON object. Kinds we don't know are skipped: the API may add new ones.
func (b *replyBuilder) handle(name string, data []byte) error {
	switch name {
	case "content_block_start": // a new block, with its fields still empty
		var e struct {
			Index int            `json:"index"`
			Block map[string]any `json:"content_block"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return fmt.Errorf("decoding %s: %w", name, err)
		}
		b.open[e.Index] = e.Block

	case "content_block_delta": // a piece to add to an open block
		var e struct {
			Index int `json:"index"`
			Delta struct {
				Type      string `json:"type"`
				Text      string `json:"text"`
				Thinking  string `json:"thinking"`
				Signature string `json:"signature"`
			} `json:"delta"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return fmt.Errorf("decoding %s: %w", name, err)
		}
		block, ok := b.open[e.Index]
		if !ok {
			return fmt.Errorf("%s for block %d, which isn't open", name, e.Index)
		}
		switch e.Delta.Type {
		case "text_delta":
			addTo(block, "text", e.Delta.Text)
			b.onText(e.Delta.Text) // the whole point: show it now
		case "thinking_delta":
			addTo(block, "thinking", e.Delta.Thinking)
		case "signature_delta":
			addTo(block, "signature", e.Delta.Signature)
		}

	case "content_block_stop": // the block is finished: add it to the reply
		var e struct {
			Index int `json:"index"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return fmt.Errorf("decoding %s: %w", name, err)
		}
		block, ok := b.open[e.Index]
		if !ok {
			return fmt.Errorf("%s for block %d, which isn't open", name, e.Index)
		}
		delete(b.open, e.Index)
		finished, err := finishBlock(block)
		if err != nil {
			return fmt.Errorf("block %d: %w", e.Index, err)
		}
		b.reply.Content = append(b.reply.Content, finished)
	}
	return nil // "ping", and any kind we don't know yet
}
```

</details>

```sh
go test ./claude/ -run TestBuilder -v
```

```
=== RUN   TestBuilderBuildsABlock
--- PASS: TestBuilderBuildsABlock (0.00s)
=== RUN   TestBuilderRejectsAPieceForNoBlock
--- PASS: TestBuilderRejectsAPieceForNoBlock (0.00s)
PASS
ok  	goagent/claude	0.003s
```

### Part 4: the reply builder, message events

**Where it fits:** the blocks are only part of the reply. The rest (the
id, why it stopped, the token counts) comes in the events around the
blocks. And one event, `error`, means something broke.

**What each event adds**, with the values from our example:

| Event | What's in its data | What `handle` does with it |
|---|---|---|
| `message_start` | the reply so far: id `msg_1`, model, 91 input tokens | `b.reply = e.Message` |
| `message_delta` | why it stopped (`end_turn`), and 129 output tokens | copy them into `b.reply` |
| `message_stop` | nothing | `b.done = true`: the reply is whole |
| `error` | an error, in the same JSON shape as an error reply | return it as an error |

Two details:

- The output token count in `message_delta` is a **total**, not a piece
  to add. So **set** `b.reply.Usage.OutputTokens`, don't add to it.
- The `error` data is
  `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`.
  That's exactly the body of an error reply, which `newAPIError` (Chapter
  2) already reads. So use it again instead of writing a second reader:
  that's DRY again. The status really was 200 (the stream started
  fine), and there are no headers for this error, so pass `nil` for them.
  (`header.Get` on a `nil` header just returns `""`.)

**Why isn't this error retried?** Look at what `Retryable()` says about
status 200: no. That happens to be right. By the time an `error` event
arrives, part of the answer may already be on the screen. Sending the
request again would print a second, different answer after half of the
old one.

**The tests.** The first feeds the three message events and checks the
reply. The second feeds one `error` event.

> **Your turn.** Add this to the end of `claude/stream_test.go`:

```go
func TestBuilderFillsInTheMessage(t *testing.T) {
	b := newReplyBuilder(func(string) {})

	feed(t, b, "message_start", `{"type":"message_start","message":{"id":"msg_1","model":"claude-haiku-5-5","content":[],"usage":{"input_tokens":91,"output_tokens":4}}}`)
	feed(t, b, "message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":129}}`)
	assert.False(t, b.done) // not finished yet
	feed(t, b, "message_stop", `{"type":"message_stop"}`)

	assert.True(t, b.done)
	assert.Equal(t, "msg_1", b.reply.ID)
	assert.Equal(t, "claude-haiku-5-5", b.reply.Model)
	assert.Equal(t, "end_turn", b.reply.StopReason)
	assert.Equal(t, Usage{InputTokens: 91, OutputTokens: 129}, b.reply.Usage)
}

func TestBuilderReturnsAnErrorEvent(t *testing.T) {
	b := newReplyBuilder(func(string) {})

	err := b.handle("error", []byte(`{"type": "error", "error": {"type": "overloaded_error", "message": "Overloaded"}}`))

	assert.EqualError(t, err, "the reply stream broke off: API error 200 overloaded_error: Overloaded (request )")
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.False(t, apiErr.Retryable()) // the status was 200: not worth retrying
}
```

The request id in the error message is empty, because the `error` event
has none. That's why the message ends in `(request )`.

```sh
go test ./claude/ -run TestBuilder
```

This time the tests compile, because `handle` exists. But `handle`
skips these four event kinds (they fall through to `return nil`), so
nothing gets filled in:

```
--- FAIL: TestBuilderFillsInTheMessage (0.00s)
    stream_test.go:77: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s4a/claude/stream_test.go:77
        	Error:      	Should be true
        	Test:       	TestBuilderFillsInTheMessage
    stream_test.go:78: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s4a/claude/stream_test.go:78
        	Error:      	Not equal: 
        	            	expected: "msg_1"
        	            	actual  : ""
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1 +1 @@
        	            	-msg_1
        	            	+
        	Test:       	TestBuilderFillsInTheMessage
    stream_test.go:79: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s4a/claude/stream_test.go:79
        	Error:      	Not equal: 
        	            	expected: "claude-haiku-5-5"
        	            	actual  : ""
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1 +1 @@
        	            	-claude-haiku-5-5
        	            	+
        	Test:       	TestBuilderFillsInTheMessage
    stream_test.go:80: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s4a/claude/stream_test.go:80
        	Error:      	Not equal: 
        	            	expected: "end_turn"
        	            	actual  : ""
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1 +1 @@
        	            	-end_turn
        	            	+
        	Test:       	TestBuilderFillsInTheMessage
    stream_test.go:81: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s4a/claude/stream_test.go:81
        	Error:      	Not equal: 
        	            	expected: claude.Usage{InputTokens:91, OutputTokens:129}
        	            	actual  : claude.Usage{InputTokens:0, OutputTokens:0}
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1,4 +1,4 @@
        	            	 (claude.Usage) {
        	            	- InputTokens: (int) 91,
        	            	- OutputTokens: (int) 129
        	            	+ InputTokens: (int) 0,
        	            	+ OutputTokens: (int) 0
        	            	 }
        	Test:       	TestBuilderFillsInTheMessage
--- FAIL: TestBuilderReturnsAnErrorEvent (0.00s)
    stream_test.go:89: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s4a/claude/stream_test.go:89
        	Error:      	An error is expected but got nil.
        	Test:       	TestBuilderReturnsAnErrorEvent
    stream_test.go:91: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-parts/s4a/claude/stream_test.go:91
        	Error:      	An error is expected but got nil.
        	            	expected: *claude.APIError
        	Test:       	TestBuilderReturnsAnErrorEvent
FAIL
FAIL	goagent/claude	0.003s
FAIL
```

Every `actual` is empty: `""`, `0`, `nil`. That's the list of what's
missing.

> **Your turn.** In `claude/stream.go`, add `"net/http"` to the imports.
> In `handle`, add four more cases to the `switch`:
>
> - `case "message_start":` decode into
>   `` struct{ Message Response `json:"message"` } ``, then
>   `b.reply = e.Message`. Put this case first, so the cases are in the
>   order the events arrive.
> - `case "message_delta":` (after the block cases) decode into a struct
>   with a `Delta` struct (`` `json:"delta"` ``) holding
>   `` StopReason string `json:"stop_reason"` ``, and
>   `` Usage Usage `json:"usage"` ``. Then
>   `b.reply.StopReason = e.Delta.StopReason` and
>   `b.reply.Usage.OutputTokens = e.Usage.OutputTokens`.
> - `case "message_stop":` `b.done = true`.
> - `case "error":`
>   `return fmt.Errorf("the reply stream broke off: %w", newAPIError(http.StatusOK, nil, data))`.

<details>
<summary>Show the solution</summary>

The new first case of the `switch` in `handle`:

```go
	case "message_start": // the reply's id, model, and input token count
		var e struct {
			Message Response `json:"message"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return fmt.Errorf("decoding %s: %w", name, err)
		}
		b.reply = e.Message
```

And the three new last cases, after `content_block_stop`:

```go
	case "message_delta": // why it stopped, and the output token count
		var e struct {
			Delta struct {
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Usage Usage `json:"usage"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return fmt.Errorf("decoding %s: %w", name, err)
		}
		b.reply.StopReason = e.Delta.StopReason
		b.reply.Usage.OutputTokens = e.Usage.OutputTokens // a total, not a step

	case "message_stop":
		b.done = true

	case "error": // trouble after the 200 OK: same JSON as an error reply
		return fmt.Errorf("the reply stream broke off: %w",
			newAPIError(http.StatusOK, nil, data))
```

The imports of `claude/stream.go` are now:

```go
import (
	"encoding/json"
	"fmt"
	"net/http"
)
```

</details>

```sh
go test ./claude/ -run TestBuilder -v
```

```
=== RUN   TestBuilderBuildsABlock
--- PASS: TestBuilderBuildsABlock (0.00s)
=== RUN   TestBuilderRejectsAPieceForNoBlock
--- PASS: TestBuilderRejectsAPieceForNoBlock (0.00s)
=== RUN   TestBuilderFillsInTheMessage
--- PASS: TestBuilderFillsInTheMessage (0.00s)
=== RUN   TestBuilderReturnsAnErrorEvent
--- PASS: TestBuilderReturnsAnErrorEvent (0.00s)
PASS
ok  	goagent/claude	0.003s
```

The builder is done. It knows every event kind in a reply.

### Part 5: `readReply`, the whole stream

**Where it fits:** this is where the pieces meet. `readReply` takes the
stream, makes a builder, and lets `readEvents` (Step 1) hand every event
to `b.handle`. At the end it returns the reply.

```go
// readReply reads a streamed reply from r and builds the Response.
func readReply(r io.Reader, onText func(text string)) (*Response, error)
```

**What it does**, with an example. This is the goal from the start of
this step. IN is a whole stream (two blocks this time). Here is what the
builder holds after each event:

```text
 event                            open (still being filled in)     reply.Content (finished)
 ───────────────────────────────  ───────────────────────────────  ──────────────────────────
 content_block_start  index 0     0: thinking, signature ""        (empty)
 content_block_delta  index 0     0: thinking, signature ""        (empty)
 content_block_delta  index 0     0: thinking, signature "CAQS…"   (empty)
 content_block_stop   index 0     (empty)                          [thinking]
 content_block_start  index 1     1: text ""                       [thinking]
 content_block_delta  index 1     1: text "The ball"               [thinking]
 content_block_delta  index 1     1: text "The ball costs $0.05."  [thinking]
 content_block_stop   index 1     (empty)                          [thinking, text]
```

Same as Part 3: each block starts in `open`, is filled in there, and
moves to `reply.Content` when it stops. The `index` keeps the two blocks
apart.

**One more check: did the reply really end?** A connection can close
early, with no `error` event. Then `readEvents` just sees the end of the
stream and returns `nil`, and no error happened anywhere. Without a
check, goagent would treat half an answer as a whole one. The proof the
reply is whole is `message_stop`, which set `b.done` in Part 4. So:

```text
 readEvents returns an error  ──►  return that error
 b.done is false              ──►  return an error: the stream ended early
 otherwise                    ──►  return &b.reply
```

**The tests.** The first uses a real streamed reply from the API,
shortened: the thinking block (its signature cut to 8 characters) and a
text block in two pieces. It's the IN from the start of this step. The
second sends only `message_start` and then ends: what a dropped
connection looks like.

`strings.NewReader(s)` turns a string into an `io.Reader`, so the test
can give `readReply` the stream without any network.

> **Your turn.** In `claude/stream_test.go`, add `"strings"` to the
> imports, and add this to the end of the file:

```go
// streamedReply is a real streamed reply from the API, shortened: a
// thinking block (its signature cut short), then a text block in two pieces.
const streamedReply = `event: message_start
data: {"type":"message_start","message":{"model":"claude-haiku-5-5","id":"msg_1","type":"message","role":"assistant","content":[],"stop_reason":null,"usage":{"input_tokens":91,"output_tokens":4}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}

event: ping
data: {"type": "ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"CAQS3wUK"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"The ball"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":" costs $0.05."}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":129}}

event: message_stop
data: {"type":"message_stop"}

`

func TestReadReplyBuildsTheReply(t *testing.T) {
	var pieces []string

	reply, err := readReply(strings.NewReader(streamedReply),
		func(text string) { pieces = append(pieces, text) })

	require.NoError(t, err)
	assert.Equal(t, []string{"The ball", " costs $0.05."}, pieces)

	// The same reply Send would have built from one big JSON object.
	assert.Equal(t, "msg_1", reply.ID)
	assert.Equal(t, "end_turn", reply.StopReason)
	assert.Equal(t, Usage{InputTokens: 91, OutputTokens: 129}, reply.Usage)
	assert.Equal(t, "The ball costs $0.05.", reply.Text())
	require.Len(t, reply.Content, 2)
	thinking, err := json.Marshal(reply.Content[0]) // as it will go back to the API
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"thinking","thinking":"","signature":"CAQS3wUK"}`, string(thinking))
}

func TestReadReplyThatEndsEarly(t *testing.T) {
	// The connection closes after the first event, without an error event.
	stream := `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","content":[]}}

`

	_, err := readReply(strings.NewReader(stream), func(string) {})

	assert.EqualError(t, err, "the reply stream ended before message_stop")
}
```

```sh
go test ./claude/ -run TestReadReply
```

```
# goagent/claude [goagent/claude.test]
claude/stream_test.go:139:16: undefined: readReply
claude/stream_test.go:163:12: undefined: readReply
FAIL	goagent/claude [build failed]
FAIL
```

> **Your turn.** In `claude/stream.go`, add `"errors"` and `"io"` to the
> imports, and add `readReply` with the signature above:
>
> 1. `b := newReplyBuilder(onText)`.
> 2. `if err := readEvents(r, b.handle); err != nil { return nil, err }`.
>    `b.handle` without brackets is a **method value**: the method,
>    tied to this `b`, passed along like any function (like `clock.wait`
>    in Chapter 4). `readEvents` calls it once per event, and every call
>    updates the same `b`.
> 3. If `!b.done`, return
>    `nil, errors.New("the reply stream ended before message_stop")`.
> 4. `return &b.reply, nil`.

<details>
<summary>Show the solution</summary>

Add to `claude/stream.go`:

```go
// readReply reads a streamed reply from r and builds from its events the
// same Response a non-streamed request returns. It calls onText with each
// piece of text as it arrives.
func readReply(r io.Reader, onText func(text string)) (*Response, error) {
	b := newReplyBuilder(onText)
	if err := readEvents(r, b.handle); err != nil {
		return nil, err
	}
	if !b.done {
		// The connection closed early, without an error: the reply is cut short.
		return nil, errors.New("the reply stream ended before message_stop")
	}
	return &b.reply, nil
}
```

The imports of `claude/stream.go` are now:

```go
import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)
```

</details>

```sh
go test ./claude/ -run TestReadReply -v
```

```
=== RUN   TestReadReplyBuildsTheReply
--- PASS: TestReadReplyBuildsTheReply (0.00s)
=== RUN   TestReadReplyThatEndsEarly
--- PASS: TestReadReplyThatEndsEarly (0.00s)
PASS
ok  	goagent/claude	0.002s
```

Notice what we haven't needed so far: a network. Every test in Parts 1
to 5 gives the code a string. That's why we split the work this way:
the hard part (building the reply) is tested with plain strings, and
only the last, small part talks to a server.

### Part 6: `Stream`, ask the API for a stream

**Where it fits:** the top. `Stream` is what the rest of goagent calls.
It sends the request, asking for a stream, and hands the body to
`readReply`.

**What it does**, with an example:

```text
 IN:  Request{Model: "claude-haiku-5-5"}, and an onText function
 SENT to the API: {"model":"claude-haiku-5-5","max_tokens":0,"messages":null,"stream":true}
 OUT: the Response from readReply, and onText called with each piece of text
```

Two new things:

1. `Request` gets one field, so the request body can say
   `"stream": true`:

   ```go
   Stream bool `json:"stream,omitempty"` // true: send the reply in pieces
   ```

   `omitempty` leaves the field out when it's `false`, so `Send`'s
   requests look exactly as they did.

2. The method itself:

   ```go
   func (c *Client) Stream(ctx context.Context, req Request, onText func(text string)) (*Response, error)
   ```

   It sets `req.Stream = true`. That doesn't change the caller's
   request: `req` is passed by value, so `Stream` has its own copy.
   Then it calls `post`, the same as `Send` does. Remember the rule from
   "Who reads the body, and who closes it": on a 200, the caller of
   `post` reads the body, so the caller closes it. So:
   `defer resp.Body.Close()`, then `return readReply(resp.Body, onText)`.

**The test.** This one does need a server, because it checks what
`Stream` sends. `fakeAPI` from Chapter 2 takes any handler, so the
handler here sets the content type and writes the stream text.
`io.WriteString(w, s)` writes a string to any `io.Writer`. The helper
also keeps the request body it got, so the test can check that it asked
for a stream.

> **Your turn.** In `claude/stream_test.go`, add `"io"` and `"net/http"`
> to the imports, and add this to the end of the file:

```go
// streamingAPI is a fake API that answers every request with stream, the
// way the real one does. It also keeps the last request body it got.
func streamingAPI(t *testing.T, stream string) (*Client, *[]byte) {
	var got []byte
	client := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		w.Header().Set("content-type", "text/event-stream")
		io.WriteString(w, stream)
	})
	return client, &got
}

func TestStreamAsksForAStream(t *testing.T) {
	client, sent := streamingAPI(t, streamedReply)

	reply, err := client.Stream(t.Context(), Request{Model: "claude-haiku-5-5"}, func(string) {})

	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"claude-haiku-5-5","max_tokens":0,"messages":null,"stream":true}`,
		string(*sent)) // we asked for a stream
	assert.Equal(t, "The ball costs $0.05.", reply.Text()) // and read one
}
```

```sh
go test ./claude/ -run TestStream
```

```
# goagent/claude [goagent/claude.test]
claude/stream_test.go:185:23: client.Stream undefined (type *Client has no field or method Stream)
FAIL	goagent/claude [build failed]
FAIL
```

> **Your turn.**
>
> 1. In `claude/types.go`, add the `Stream` field above to `Request`, as
>    its last field.
> 2. In `claude/client.go`, add `Stream` with the signature above, after
>    `Send`. Four steps: `req.Stream = true`;
>    `resp, err := c.post(ctx, req)` and return the error if there is
>    one; `defer resp.Body.Close()`; `return readReply(resp.Body, onText)`.

<details>
<summary>Show the solution</summary>

`claude/types.go`, the new last field of `Request`:

```go
type Request struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    string    `json:"system,omitempty"` // standing instructions; left out when empty
	Messages  []Message `json:"messages"`
	Stream    bool      `json:"stream,omitempty"` // true: send the reply in pieces
}
```

`claude/client.go`, after `Send`:

```go
// Stream makes one request and asks for the reply in pieces. It calls
// onText with each piece of text the moment it arrives, and returns the
// whole reply at the end, the same Response that Send would have built.
func (c *Client) Stream(ctx context.Context, req Request, onText func(text string)) (*Response, error) {
	req.Stream = true // req is our own copy: the caller's stays as it was
	resp, err := c.post(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	return readReply(resp.Body, onText)
}
```

</details>

```sh
go test ./claude/ -run TestStream -v
```

```
=== RUN   TestStreamAsksForAStream
--- PASS: TestStreamAsksForAStream (0.00s)
PASS
ok  	goagent/claude	0.004s
```

And everything together:

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.005s
ok  	goagent/claude	0.006s
```

#### What you built

Here's the picture from the start of this step again. Every box now has
code and a test:

```text
 Stream(ctx, req, onText)               Part 6   TestStreamAsksForAStream
   └─ readReply(body, onText)           Part 5   TestReadReplyBuildsTheReply
        │                                        TestReadReplyThatEndsEarly
        └─ readEvents(body, b.handle)   Step 1
             └─ b.handle(name, data)    Part 3   TestBuilderBuildsABlock
                  │                              TestBuilderRejectsAPieceForNoBlock
                  │                     Part 4   TestBuilderFillsInTheMessage
                  │                              TestBuilderReturnsAnErrorEvent
                  ├─ addTo(...)         Part 1   TestAddTo
                  │                              TestAddToAFieldThatIsNotThereYet
                  └─ finishBlock(...)   Part 2   TestFinishBlockKeepsEveryField
```

And the one idea under all of it, one last time: each block **starts**
empty, gets **deltas** added with `addTo`, and on **stop** becomes a
`ContentBlock` with `finishBlock`.

The client can stream now. Nothing uses it yet: `main` still calls
`Send`.

## Step 3: Print as it arrives

`run` takes a `messageSender`, anything with this method:

```go
Send(ctx context.Context, req claude.Request) (*claude.Response, error)
```

`*claude.Client` has a `Send`, but now we want `Stream`, which takes one
more argument. So we write a small type that has a `Send` and calls
`Stream` inside it. A type like that, whose only job is to make one
thing fit where something else is expected, is called an **adapter**,
like a plug adapter for a foreign socket.

```go
type streamer struct {
	client *claude.Client
	out    io.Writer // where the words go (stdout)
}
```

Its `Send` calls `s.client.Stream(ctx, req, ...)` and passes, as the
third argument, a function written right there that prints each piece:

```go
func(text string) {
	fmt.Fprint(s.out, text) // no newline: the pieces join up into the answer
}
```

A function written inline like this is a **function literal**. It can
use `s` from the method around it.

Now who prints the answer? Until now, `run` did, with
`fmt.Fprintln(stdout, reply.Text())` after `ask` returned. But by then
the streamer has already printed every word. If `run` kept its line,
every answer would appear twice. So printing the words moves to the
sender, because it's the only one that sees them as they arrive. `run`
only ends the line.

`main` builds the streamer around the client, and the retrier around
the streamer:

```go
sender := newRetrier(&streamer{client: client, out: os.Stdout}, os.Stderr)
```

Why that order? If the API answers 529 before any words, `post` returns
an `*APIError`, `Stream` returns it, the streamer returns it, and the
retrier sees it and tries again, exactly as in Chapter 4. Nothing was
printed, so nothing is printed twice.

#### The path of one answer

Several pieces pass one answer along, each handing it to the next. This
picture shows who calls whom, from `run` down to the terminal and back:

```text
 run ──────────────► sender.Send              asks for one answer; the sender
                       │                      is the retrier, which tries again
                       │                      if the API is busy
                       │
                       ▼
                    streamer.Send             calls client.Stream, passing a
                       │                      function that prints text
                       ▼
                    client.Stream
                       ├──► post              sends the request, returns the body
                       │
                       └──► readReply(body, onText)
                              │
                              ▼
                            readEvents        reads one event at a time
                              │
                              ▼
                            b.handle          for a text_delta "The ball":
                              │               b.onText("The ball")
                              ▼
                            fmt.Fprint        "The ball" appears on the terminal
                              │
                              ▼
 run ◄────────────── returns the reply        run ends the line and prints stats
```

Only the last two steps show words. The rest is plumbing that gets the
words there, which is why each piece has one small job.

> **Your turn.**
>
> 1. Create `streamer.go` in package `main` with the `streamer` struct
>    above and its method
>    `func (s *streamer) Send(ctx context.Context, req claude.Request) (*claude.Response, error)`.
> 2. In `main.go`, in `run`, replace
>    `fmt.Fprintln(stdout, reply.Text())` with
>    `fmt.Fprintln(stdout) // the sender already printed the words; end the line`.
> 3. In `main.go`, in `main`, replace `sender := newRetrier(client, os.Stderr)`
>    with the line above.

Now run the tests, before changing them:

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
--- FAIL: TestRunRemembersTheConversation (0.00s)
    main_test.go:70: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-s3a/main_test.go:70
        	Error:      	Not equal: 
        	            	expected: "Paris.\nAbout 2 million.\n"
        	            	actual  : "\n\n"
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1,3 +1,3 @@
        	            	-Paris.
        	            	-About 2 million.
        	            	 
        	            	+
        	            	+
        	Test:       	TestRunRemembersTheConversation
--- FAIL: TestRunDropsAQuestionThatFailed (0.00s)
    main_test.go:92: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-s3a/main_test.go:92
        	Error:      	Not equal: 
        	            	expected: "Hello!\n"
        	            	actual  : "\n"
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1,2 +1,2 @@
        	            	-Hello!
        	            	 
        	            	+
        	Test:       	TestRunDropsAQuestionThatFailed
--- FAIL: TestRunSurvivesABusyAPI (0.00s)
    main_test.go:122: 
        	Error Trace:	/home/rijojohn/goagent-book/.book/scratch/ch05-s3a/main_test.go:122
        	Error:      	Not equal: 
        	            	expected: "Hello!\n"
        	            	actual  : "\n"
        	            	
        	            	Diff:
        	            	--- Expected
        	            	+++ Actual
        	            	@@ -1,2 +1,2 @@
        	            	-Hello!
        	            	 
        	            	+
        	Test:       	TestRunSurvivesABusyAPI
FAIL
FAIL	goagent	0.012s
ok  	goagent/claude	0.024s
FAIL
make: *** [Makefile:10: check] Error 1
```

The three `run` tests expected the answers on stdout, and got only the
line ends. That's correct: `run` no longer prints the words, and the
senders in these tests don't print them either. Two use `fakeSender`;
one uses the real client through `Send`.

Fix the fake first. The real streamer prints each reply's text, so the
fake should too. Give it a field `out io.Writer`, and in its `Send`,
just before the `return`, print the reply's text there, all at once, as
if it were a stream of one piece:

```go
if f.out != nil && next.reply != nil {
	fmt.Fprint(f.out, next.reply.Text()) // all at once: a stream of one piece
}
```

`f.out != nil`: the retrier tests in `retry_test.go` make `fakeSender`s
without `out`, and don't check stdout at all. A `nil` `out` means "print
nowhere", so those tests stay as they are.
`next.reply != nil`: an answer that's an error has no reply to print.

The third test, `TestRunSurvivesABusyAPI`, is the most useful one,
because it runs the real client against a fake server. Make it test
streaming too: the fake server's second answer becomes a stream, and the
retrier wraps a streamer instead of the client, the same way `main`
does.

> **Your turn.**
>
> 1. In `main_test.go`, add the field `out io.Writer` to `fakeSender`,
>    and the `if` block above to its `Send`, just before
>    `return next.reply, next.err`.
> 2. In `TestRunRemembersTheConversation` and
>    `TestRunDropsAQuestionThatFailed`, move the line
>    `var stdout, stderr bytes.Buffer` up to the top, and make the fake
>    print into `stdout`: `sender := &fakeSender{out: &stdout, answers: ...}`.
>    The answers and the asserts stay as they are.
> 3. In `TestRunSurvivesABusyAPI`, replace the line that writes the
>    second answer, `` w.Write([]byte(`{"content":...}`)) ``, with a stream:
>    set the header `content-type: text/event-stream` and write the
>    events with `io.WriteString` (the solution has them: the text
>    `Hello!` in two pieces, `Hel` and `lo!`). Then replace
>    `sender := newRetrier(client, &stderr)` with
>    `sender := newRetrier(&streamer{client: client, out: &stdout}, &stderr)`.
>    The asserts stay as they are: the test still expects `"Hello!\n"`.
> 4. Add `"fmt"` and `"io"` to `main_test.go`'s imports.

<details>
<summary>Show the solution</summary>

`streamer.go`:

```go
package main

import (
	"context"
	"fmt"
	"io"

	"goagent/claude"
)

// streamer is a messageSender that asks for each reply as a stream and
// prints the text to out the moment it arrives. It adapts
// claude.Client's Stream to the Send that run and chat already use, so
// neither of them changes.
type streamer struct {
	client *claude.Client
	out    io.Writer // where the words go (stdout)
}

func (s *streamer) Send(ctx context.Context, req claude.Request) (*claude.Response, error) {
	return s.client.Stream(ctx, req, func(text string) {
		fmt.Fprint(s.out, text) // no newline: the pieces join up into the answer
	})
}
```

`main.go`, the changed line in `run`:

```go
		fmt.Fprintln(stdout) // the sender already printed the words; end the line
```

`main.go`, the end of `main`:

```go
	// main builds the real pieces and hands them to run.
	client := claude.NewClient(apiKey, claude.DefaultBaseURL,
		&http.Client{Timeout: 2 * time.Minute})
	// The streamer prints each answer as it arrives; the retrier around it
	// tries again when the API is busy. run can't tell the difference:
	// all of them are messageSenders.
	sender := newRetrier(&streamer{client: client, out: os.Stdout}, os.Stderr)
	if err := run(context.Background(), sender, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fail("%v", err)
	}
}
```

`main_test.go`, the fake:

```go
// fakeSender satisfies messageSender without any network. It hands out
// its answers in order and remembers every request it got. Like the real
// streamer, it prints each reply's text to out (if out is set).
type fakeSender struct {
	answers []answer         // what to return, one per call
	got     []claude.Request // every request run sent, in order
	out     io.Writer        // where to print the replies; nil: nowhere
}

func (f *fakeSender) Send(ctx context.Context, req claude.Request) (*claude.Response, error) {
	// Keep a copy of the messages: run goes on using its history slice
	// after Send returns, and could overwrite what this one points at.
	req.Messages = slices.Clone(req.Messages)
	f.got = append(f.got, req)
	next := f.answers[len(f.got)-1]
	if f.out != nil && next.reply != nil {
		fmt.Fprint(f.out, next.reply.Text()) // all at once: a stream of one piece
	}
	return next.reply, next.err
}
```

`main_test.go`, the start of the first two tests:

```go
func TestRunRemembersTheConversation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	sender := &fakeSender{out: &stdout, answers: []answer{
		{reply: textReply("Paris.")},
		{reply: textReply("About 2 million.")},
	}}
	...
}

func TestRunDropsAQuestionThatFailed(t *testing.T) {
	var stdout, stderr bytes.Buffer
	sender := &fakeSender{out: &stdout, answers: []answer{
		{err: errors.New("network down")},
		{reply: textReply("Hello!")},
	}}
	...
}
```

`main_test.go`, the whole busy-API test:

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
		// Then the answer, as a stream in two pieces.
		w.Header().Set("content-type", "text/event-stream")
		io.WriteString(w, `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","content":[]}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo!"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}

event: message_stop
data: {"type":"message_stop"}

`)
	}))
	t.Cleanup(server.Close)
	// The real client, wrapped the way main wraps it, but with a fake clock.
	client := claude.NewClient("test-key", server.URL, server.Client())
	var stdout, stderr bytes.Buffer
	sender := newRetrier(&streamer{client: client, out: &stdout}, &stderr)
	sender.wait = (&waitRecorder{}).wait

	err := run(context.Background(), sender, strings.NewReader("Hi\n"), &stdout, &stderr)

	assert.NoError(t, err)
	assert.Equal(t, "Hello!\n", stdout.String()) // one question, one answer
	assert.Equal(t, 2, calls)                    // busy once, then fine
	assert.Contains(t, stderr.String(), "API error 529 overloaded_error")
}
```

</details>

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.015s
ok  	goagent/claude	0.022s
```

## Try it

```sh
make build
```

```
/usr/local/go/bin/go build -o goagent .
```

The same question as at the start:

```sh
time (printf 'Explain Go channels in about 300 words.\n' | ./goagent 2>/dev/null | head -c 60; echo)
```

```
Channels are Go's built-in mechanism for communication betwe
( printf 'Explain Go channels in about 300 words.\n' | ./goagent 2> /dev/null)  0.03s user 0.03s system 4% cpu 1.451 total
```

1.45 seconds to the first words, instead of 4.66. The whole answer still
takes as long as before; what changed is how long you stare at nothing.
(Your times will differ. Here `head` stops after 60 characters, and
goagent stops at its next print, so `time` measures almost exactly "time
until the first words".)

Run it without `head` and watch the words appear:

```sh
printf 'Write a haiku about the Go programming language.\n' | ./goagent
```

```
> Goroutines hum light,
channels pass their quiet words,
garbage swept, clean code.
[stop: end_turn, tokens in: 60, out: 33]
> 
```

On paper, that looks just like Chapter 4. On your screen, the lines
appear a few words at a time.

Now the test that matters most: a thinking block, built from pieces,
going back to the API. The bat-and-ball puzzle makes Haiku think every
time, and the second question sends the whole history back, thinking
block included:

```sh
printf 'A bat and a ball cost 1.10 in total. The bat costs 1.00 more than the ball. How much is the ball? Think it through.\nAnd the bat?\n' | ./goagent
```

```
> The ball costs $0.05.

Let the ball cost x. The bat costs x + 1.00, so x + (x + 1.00) = 1.10, which gives 2x = 0.10 and x = 0.05. Check: the bat is $1.05, and $1.05 + $0.05 = $1.10.
[stop: end_turn, tokens in: 91, out: 145]
> The bat costs $1.05.
[stop: end_turn, tokens in: 245, out: 12]
> 
```

The second answer worked, so the API accepted the thinking block we put
together. (145 output tokens for a short answer: the rest was the
thinking.) To see that it really checked, break it on purpose: in
`claude/stream.go`, delete the `case "signature_delta":` and the line
under it, then `make build` and run the same command:

```
> The ball costs 0.05 (5 cents).

Check: if the ball is 0.05, the bat is 1.05, which is 1.00 more than the ball. Together they cost 0.05 + 1.05 = 1.10.
[stop: end_turn, tokens in: 91, out: 136]
> goagent: API error 400 invalid_request_error: messages.1.content.0.thinking: each thinking block must contain thinking (request req_011CheEk3WV262tFP2TAvnYz)
> 
```

Without its signature, the block went back as
`{"signature":"","thinking":"","type":"thinking"}`, and the API refused
it. (Its message talks about the `thinking` field, but the only thing
missing is the signature; with the signature back, it works.) Put the
two lines back, and `make build` again.

## What this chapter doesn't do

- **Tool calls can't be streamed yet.** A `tool_use` block's input
  arrives as `input_json_delta` pieces of JSON text, which our builder
  skips. Chapter 6 adds them, when Claude starts asking for tools.
- **Two text blocks in one answer run together.** The pieces of both are
  printed one after the other with nothing between them. Until tools
  arrive, an answer has one text block, so it doesn't come up.
- **An error partway through isn't retried.** By then some of the answer
  is on the screen, and a second try would print a different answer after
  half of the first. goagent shows the error and you ask again.
- **A reply that takes more than 2 minutes is cut off.** `main` gives
  the `http.Client` a 2-minute `Timeout`, and that time limit covers
  reading the whole body, stream included. With `maxTokens` at 1024,
  Haiku finishes in seconds. Chapter 12 replaces the fixed limit with
  Ctrl-C.
- **Very long lines.** `bufio.Scanner` refuses a line longer than 64 KB
  (it returns the error `token too long`). The API's longest lines, the
  thinking signatures, are a few KB.
- **A line that ends with a lone carriage return** (`\r`, no `\n`) is
  allowed by the SSE standard, but `bufio.Scanner` doesn't split there.
  The Claude API ends lines with `\n`.

## Commit

```sh
make check
git add -A
git commit -m "Chapter 5: stream replies and print them as they arrive"
```

## What you should now be able to answer

**1. What does a server-sent event look like, and what ends one?**

<details>
<summary>Answer</summary>

A few `field: value` lines: `event: <name>` and `data: <text>`. A blank
line ends the event. Lines starting with a colon are comments, and an
event that never gets its blank line is dropped.

</details>

**2. Why does `post` not close the response body when the status is 200,
but does when it isn't?**

<details>
<summary>Answer</summary>

Whoever reads the body closes it. On a 200, `post` hands the unread body
to its caller (`Send` reads it all, `Stream` reads it as events), so the
caller closes it with `defer`. If `post` closed it, the caller would
find it closed. On any other status, `post` reads the error body itself,
so it closes it.

</details>

**3. Why do blocks being built live in a `map[string]any`, not in a
`ContentBlock`?**

<details>
<summary>Answer</summary>

A block has fields we don't read, like a thinking block's `signature`,
and the API wants them all back. A map keeps every field, known or not,
while deltas add to them. When the block is finished, it's turned into
JSON and decoded into a `ContentBlock`, which keeps those bytes and
sends them back as they are.

</details>

**4. What does `text, _ := block["text"].(string)` do when the field
isn't there?**

<details>
<summary>Answer</summary>

`block["text"]` gives `nil`, and the type assertion to `string` fails.
With two results that isn't a crash: `text` is `""` and the second result
(ignored here) is `false`. `""` is the right start for adding pieces.

</details>

**5. Why does `readReply` return an error when there's no
`message_stop`, even though nothing else went wrong?**

<details>
<summary>Answer</summary>

A connection can close early without any error event, and then
`readEvents` just sees the end of the stream. Without the check, goagent
would put half an answer into the history as if it were whole.
`message_stop` is the only proof the reply is complete.

</details>

**6. The streamer goes inside the retrier, not around it. Why?**

<details>
<summary>Answer</summary>

`run` needs one `messageSender`, and the retrier must be on the outside
to retry what the streamer returns. A 529 arrives before any words, so
the streamer has printed nothing, returns the error, and the retrier
tries again. An error partway through comes back as status 200, which
`Retryable()` says no to, so a half-printed answer is never repeated.

</details>

**7. Printing the answer moved from `run` to the sender. Why?**

<details>
<summary>Answer</summary>

Only the sender sees the words as they arrive. `run` only gets the reply
when it's complete, which is too late. So the sender prints the words,
and `run` just ends the line and prints the stats, as before. `chat`
didn't change at all: it still gets one complete `*claude.Response`.

</details>

## Next chapter

goagent talks fast now, but it can only talk. Ask it about a file right
next to it:

```sh
printf 'What Go version does go.mod in this folder ask for?\n' | ./goagent
```

```
> I can't read files in this folder from here. To check, run:

grep '^go ' go.mod

That prints the "go" directive, such as "go 1.21". If you paste the contents of go.mod here, I can tell you what it asks for.
[stop: end_turn, tokens in: 63, out: 130]
> 
```

Claude can't see your computer. It can only ask. In Chapter 6 we tell
Claude that goagent has a tool, `read_file`, and what it does. Claude
answers with a request to use it (a `tool_use` block), goagent reads the
file and sends the contents back (a `tool_result`), and Claude answers
the question. Two requests, written out by hand, with no loop yet: the
smallest possible agent, from end to end.
