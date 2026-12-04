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

### Putting a block together from pieces

Now the events. This part is easier to follow with a picture first, then
the Go.

#### The idea: a block is filled in, piece by piece

Take the text block from the test at the end of this step. The API sends
it as four events. Here they are, with the block as it looks after each
one:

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

That's all there is to it:

1. **Start**: the block arrives with its fields **empty**.
2. **Delta**: each delta says "add this piece to the end of field X".
3. **Stop**: the block is finished, and goes into the reply.

A thinking block works the same way. Only the field names are different:
`thinking_delta` adds to `"thinking"`, `signature_delta` adds to
`"signature"`:

```text
 event                          the block so far
 ─────────────────────────────  ─────────────────────────────────────────────────
 content_block_start  index 0   {"type":"thinking", "thinking":"", "signature":""}
 content_block_delta  index 0   {"type":"thinking", "thinking":"", "signature":""}
   thinking_delta ""                                 ▲ adds nothing here
 content_block_delta  index 0   {"type":"thinking", "thinking":"", "signature":"CAQS3wUK"}
   signature_delta "CAQS3wUK"                                       ▲ filled in
 content_block_stop   index 0   finished: becomes reply.Content[0]
```

The `index` says **which** block a piece belongs to. Index 0 is the
first block of the reply, index 1 the second, and so on. That's how
`content_block_delta index 1` knows to go to the text block and not the
thinking block.

#### Where to keep a block while it's being filled in

We need a place to hold a half-built block. Could it be a
`ContentBlock`? No: `ContentBlock` only has `Type` and `Text`. It has no
`Thinking` or `Signature` field, so `signature_delta` would have nowhere
to go. And next chapter adds tool blocks, with yet more fields.

What we want is a container that holds **any** field name with **any**
value, like the JSON object itself. In Go, that's a **map**:

```go
map[string]any // keys are field names; values can be of any type
```

`any` means "a value of any type at all". When `json.Unmarshal` decodes
into a `map[string]any`, it keeps **every** field of the JSON object,
even ones we never planned for:

```go
var block map[string]any
json.Unmarshal([]byte(`{"type":"thinking","thinking":"","signature":""}`), &block)
// block is now map[string]any{
//     "type":      "thinking",
//     "thinking":  "",
//     "signature": "",
// }
```

Side by side:

```text
 JSON from content_block_start            map[string]any in Go
 ─────────────────────────────            ───────────────────────────
 {                                         key          value (type any)
   "type":      "thinking",       ──►      "type"       "thinking"
   "thinking":  "",               ──►      "thinking"   ""
   "signature": ""                ──►      "signature"  ""
 }
```

#### Adding a piece: `addTo`

To add `"CAQS3wUK"` to `block["signature"]`, we need the string that's
in there now. But `block["signature"]` has type `any`, and Go won't let
you add strings to an `any`: you have to say which type you expect. That's
a **type assertion**, `value.(string)`. Written with two results, it
never crashes:

```go
text, ok := block["signature"].(string)
```

| What's in `block["signature"]` | `text` | `ok` |
|---|---|---|
| a string, like `"CAQS"` | `"CAQS"` | `true` |
| nothing: the field isn't there | `""` | `false` |
| something else, like the number `3` | `""` | `false` |

Look at the middle row. If a field isn't there yet, we get `""`, which
is exactly the right place to start adding pieces. So we don't need `ok`
at all, and we can drop it with `_`. Adding a piece is then two lines:
read what's there (or `""`), and store it back with the piece on the end.

```go
// addTo adds piece to the end of the text in block[field].
func addTo(block map[string]any, field, piece string)
```

Here's `addTo` running on the two blocks above. This is real output from
a small program that calls `addTo` once per delta and prints the block
as JSON after each call:

```
content_block_start          {"text":"","type":"text"}
text_delta "The ball"        {"text":"The ball","type":"text"}
text_delta " costs $0.05."   {"text":"The ball costs $0.05.","type":"text"}

content_block_start          {"signature":"","thinking":"","type":"thinking"}
thinking_delta ""            {"signature":"","thinking":"","type":"thinking"}
signature_delta "CAQS3wUK"   {"signature":"CAQS3wUK","thinking":"","type":"thinking"}
```

(The keys come out sorted, `signature` before `thinking` before `type`.
`json.Marshal` always sorts a map's keys. More on that below.)

#### Finishing a block: map → JSON → `ContentBlock`

When `content_block_stop` arrives, the map holds the whole block. But
`reply.Content` is a `[]ContentBlock`, not a list of maps. How do we turn
one into the other?

We already have code that turns JSON into a `ContentBlock`: it's what
`Send` uses for every block of a whole reply, and since Chapter 3 it
keeps the block's exact bytes so it can send them back unchanged. So we
don't write anything new. We turn the map **back into JSON**, and
decode that JSON like any other block:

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
                                         │  append to b.reply.Content
                                         ▼
                        reply.Content = [ thinking block, ... ]
```

Look at `raw`. It holds **every** field, `signature` included, even
though `ContentBlock` has no `Signature` field. So when this reply goes
back to the API on the next turn, `MarshalJSON` sends those exact bytes,
and the API gets its signature back. That's why we don't build the
`ContentBlock` by hand: setting `Type` and `Text` ourselves would lose
`signature`, and leave `raw` empty.

Why the trip through JSON, and not straight from map to struct? Because
the only door into `ContentBlock` that fills in `raw` is
`UnmarshalJSON`, and it takes JSON. Making JSON from the map is one call,
so we use that door instead of building a second one.

One difference from a non-streamed reply: the keys are in a different
order. A whole reply sends `{"type":"thinking","thinking":"","signature":"..."}`;
ours is `{"signature":"...","thinking":"","type":"thinking"}`, because
`json.Marshal` sorts a map's keys. JSON doesn't care about the order of
keys, and, as you'll see in "Try it", neither does the API.

#### Two blocks at once: the index

A reply can have more than one block, so the builder keeps each
half-built block under its `index`. Here's the whole test stream from
the end of this step, with what's waiting to be finished (`open`) and
what's done (`reply.Content`) after each event:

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

A block moves from left to right: it starts in `open`, gets filled in
there, and moves to `reply.Content` when it stops. The next section
builds the struct that holds both columns.

### The reply builder

The events need somewhere to put what they've built so far. That's a
struct:

```go
type replyBuilder struct {
	onText func(text string)

	reply Response               // the reply so far
	done  bool                   // message_stop arrived: the reply is whole
	open  map[int]map[string]any // blocks still being written, by their index
}
```

`open` maps each block's `index` to the block being built. A map, not a
slice, so a delta for an index that never started is easy to notice:
`block, ok := b.open[e.Index]` gives `ok == false`. Once a block is
finished, `delete(b.open, e.Index)` takes it out of the map.

Its one method, `handle`, has exactly the signature `readEvents` wants:

```go
func (b *replyBuilder) handle(name string, data []byte) error
```

So the call is `readEvents(r, b.handle)`: `b.handle` without brackets
is a method value, like `clock.wait` in Chapter 4. `readEvents` calls it
once per event, and each call updates the same `b`.

Inside, a `switch name` with one case per event kind. Each case decodes
the data into a small struct that has only the fields that case needs,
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

The cases:

- `message_start`: decode into `` struct{ Message Response `json:"message"` } ``
  and set `b.reply = e.Message`. That gives the id, the model and the
  input token count.
- `content_block_start`: decode `index` and `content_block` (as a
  `map[string]any`), and put the block in `b.open[e.Index]`.
- `content_block_delta`: decode `index` and `delta`, where `delta` is a
  struct with `type`, `text`, `thinking` and `signature` (only one of the
  last three is filled in, depending on `type`). Look the block up in
  `b.open`; if it isn't there, return an error. Then a `switch` on the
  delta's type: `text_delta` adds to `"text"` **and calls
  `b.onText(e.Delta.Text)`**: that one call is the whole point of this
  chapter. `thinking_delta` adds to `"thinking"`, `signature_delta` to
  `"signature"`. Other delta types are skipped for now.
- `content_block_stop`: look the block up (error if it isn't there),
  `delete` it from `b.open`, turn it into a `ContentBlock` as described
  above, and append that to `b.reply.Content`.
- `message_delta`: decode `delta.stop_reason` and `usage` (`Usage` is
  the struct from Chapter 2), and copy `StopReason` and
  `Usage.OutputTokens` into `b.reply`. Set the output count, don't add to
  it: it's a total.
- `message_stop`: `b.done = true`.
- `error`: something broke after the `200 OK` already arrived. The data
  is `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
  exactly the shape of an error reply's body, which `newAPIError` already
  reads. So reuse it (DRY again):
  `return fmt.Errorf("the reply stream broke off: %w", newAPIError(http.StatusOK, nil, data))`.
  The status really was 200, and there are no headers for this error, so
  `nil`. (`header.Get` on a `nil` header just returns `""`.)
- Everything else, `ping` included, falls through to `return nil`.

Why isn't a broken-off stream retried? Look at what `Retryable()` says
about status 200: no. That happens to be right. By the time an `error`
event arrives, some of the answer may already be on the screen. Sending
the request again would print a second, different answer after the
first half of the old one.

### Stream

`Request` gets one field, so the request body can say
`"stream": true`:

```go
Stream bool `json:"stream,omitempty"` // true: send the reply in pieces
```

`omitempty` leaves it out when it's `false`, so `Send`'s requests look
exactly as they did.

`Stream` is then short:

```go
func (c *Client) Stream(ctx context.Context, req Request, onText func(text string)) (*Response, error)
```

It sets `req.Stream = true`. That doesn't change the caller's request:
`req` is passed by value, so `Stream` has its own copy. Then `post`, and
`defer resp.Body.Close()` (the caller of `post` reads the body, so it
closes it), and finally `return readReply(resp.Body, onText)`.

`readReply` connects the pieces:

```go
func readReply(r io.Reader, onText func(text string)) (*Response, error)
```

It makes a `replyBuilder` (with `open: map[int]map[string]any{}`, since a
`nil` map can't be written to), calls `readEvents(r, b.handle)`, and
then checks `b.done`. If the stream ended without `message_stop`, the
connection closed early and the reply is cut short, but no error was
returned anywhere. Without this check, goagent would treat half an
answer as a whole one. So return an error:
`errors.New("the reply stream ended before message_stop")`.

> **Your turn.**
>
> 1. In `claude/types.go`, add the `Stream` field above to `Request`, as
>    its last field.
> 2. In `claude/client.go`, add `Stream` with the signature above.
> 3. Create `claude/stream.go` with `readReply`, `replyBuilder` (the
>    struct above), its `handle` method, and `addTo`.
> 4. Create `claude/stream_test.go` with the three tests below.

The tests need a fake API that answers with a stream. `fakeAPI` from
Chapter 2 takes any handler, so the handler sets the content type and
writes the stream text. `io.WriteString(w, s)` writes a string to any
`io.Writer`. The helper also keeps the request body it got, so the first
test can check that it asked for a stream:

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

func TestStreamBuildsTheReply(t *testing.T) {
	client, sent := streamingAPI(t, streamedReply)
	var pieces []string // every piece of text, in the order it came

	reply, err := client.Stream(t.Context(), Request{Model: "claude-haiku-5-5"},
		func(text string) { pieces = append(pieces, text) })

	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"claude-haiku-5-5","max_tokens":0,"messages":null,"stream":true}`,
		string(*sent)) // we asked for a stream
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

func TestStreamReturnsAnErrorEvent(t *testing.T) {
	client, _ := streamingAPI(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","content":[]}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}

event: error
data: {"type": "error", "error": {"type": "overloaded_error", "message": "Overloaded"}}

`)
	var pieces []string

	_, err := client.Stream(t.Context(), Request{}, func(text string) { pieces = append(pieces, text) })

	assert.EqualError(t, err, "the reply stream broke off: API error 200 overloaded_error: Overloaded (request )")
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.False(t, apiErr.Retryable())      // the status was 200: not worth retrying
	assert.Equal(t, []string{"Hel"}, pieces) // this much was shown already
}

func TestStreamThatEndsEarly(t *testing.T) {
	// The connection closes after the first event, without an error event.
	client, _ := streamingAPI(t, `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","content":[]}}

`)

	_, err := client.Stream(t.Context(), Request{}, func(string) {})

	assert.EqualError(t, err, "the reply stream ended before message_stop")
}
```

`streamedReply` is a real streamed reply, shortened: the thinking block
from above (its signature cut to 8 characters) and a text block in two
pieces. Type it in, at the top of the file after the imports:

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
```

The imports are `encoding/json`, `io`, `net/http`, `testing`, and
testify's `assert` and `require`. A few things the tests use:

- `assert.JSONEq(t, want, got)` compares two JSON strings by meaning,
  not by bytes, so field order and spaces don't matter. Good for the
  thinking block, whose fields come out sorted.
- In the error test, the request id is empty, because the `error` event
  has none. That's why its message ends in `(request )`.
- The last test sends only `message_start` and then ends: what a dropped
  connection looks like.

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

`claude/client.go`, the whole file:

```go
package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// DefaultBaseURL is the real API. Tests pass their fake server's URL instead.
const DefaultBaseURL = "https://api.anthropic.com"

// apiVersion is the API version we were written against.
const apiVersion = "2026-10-21"

// Client sends requests to the Messages API.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

// NewClient takes everything the client depends on as parameters: the key,
// where to send requests, and the *http.Client that does the sending.
// It creates none of them itself, so a test can pass a fake server's URL
// and client.
func NewClient(apiKey, baseURL string, httpClient *http.Client) *Client {
	return &Client{apiKey: apiKey, baseURL: baseURL, httpClient: httpClient}
}

// Send makes one request and returns Claude's reply, all at once.
// A status other than 200 OK comes back as an *APIError.
func (c *Client) Send(ctx context.Context, req Request) (*Response, error) {
	resp, err := c.post(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading reply: %w", err)
	}
	var reply Response
	if err := json.Unmarshal(raw, &reply); err != nil {
		return nil, fmt.Errorf("decoding reply: %w", err)
	}
	return &reply, nil
}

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

// post sends req to /v1/messages. Send and Stream both use it, so the
// headers and the error handling are written once (DRY). On 200 OK it
// returns the response with its body still unread: closing it is the
// caller's job. Any other status comes back as an *APIError.
func (c *Client) post(ctx context.Context, req Request) (*http.Response, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encoding request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	httpReq.Header.Set("x-api-key", c.apiKey)
	httpReq.Header.Set("anthropic-version", apiVersion)
	httpReq.Header.Set("content-type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("sending request: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close() // we read it here, so we close it here
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("reading error reply: %w", err)
		}
		return nil, newAPIError(resp.StatusCode, resp.Header, raw)
	}
	return resp, nil
}
```

`claude/stream.go`:

```go
package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// readReply reads a streamed reply from r and builds from its events the
// same Response a non-streamed request returns. It calls onText with each
// piece of text as it arrives.
func readReply(r io.Reader, onText func(text string)) (*Response, error) {
	b := &replyBuilder{onText: onText, open: map[int]map[string]any{}}
	if err := readEvents(r, b.handle); err != nil {
		return nil, err
	}
	if !b.done {
		// The connection closed early, without an error: the reply is cut short.
		return nil, errors.New("the reply stream ended before message_stop")
	}
	return &b.reply, nil
}

// replyBuilder puts a reply together, one event at a time.
type replyBuilder struct {
	onText func(text string)

	reply Response               // the reply so far
	done  bool                   // message_stop arrived: the reply is whole
	open  map[int]map[string]any // blocks still being written, by their index
}

// handle takes one event. Its name says which kind it is, and its data is
// a JSON object. Kinds we don't know are skipped: the API may add new ones.
func (b *replyBuilder) handle(name string, data []byte) error {
	switch name {
	case "message_start": // the reply's id, model, and input token count
		var e struct {
			Message Response `json:"message"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return fmt.Errorf("decoding %s: %w", name, err)
		}
		b.reply = e.Message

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
		// Turn the finished block into JSON, then decode that like any
		// block, so it looks exactly like one from a non-streamed reply.
		raw, err := json.Marshal(block)
		if err != nil {
			return fmt.Errorf("encoding block %d: %w", e.Index, err)
		}
		var finished ContentBlock
		if err := json.Unmarshal(raw, &finished); err != nil {
			return fmt.Errorf("decoding block %d: %w", e.Index, err)
		}
		b.reply.Content = append(b.reply.Content, finished)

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
	}
	return nil // "ping", and any kind we don't know yet
}

// addTo adds piece to the end of the text in block[field].
func addTo(block map[string]any, field, piece string) {
	text, _ := block[field].(string) // "" if the field isn't there yet
	block[field] = text + piece
}
```

</details>

Run the three new tests:

```sh
go test ./claude/ -run TestStream -v
```

```
=== RUN   TestStreamBuildsTheReply
--- PASS: TestStreamBuildsTheReply (0.00s)
=== RUN   TestStreamReturnsAnErrorEvent
--- PASS: TestStreamReturnsAnErrorEvent (0.00s)
=== RUN   TestStreamThatEndsEarly
--- PASS: TestStreamThatEndsEarly (0.00s)
PASS
ok  	goagent/claude	0.017s
```

```sh
make check
```

```
/usr/local/go/bin/go vet ./...
/usr/local/go/bin/go test ./...
ok  	goagent	0.013s
ok  	goagent/claude	0.023s
```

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
