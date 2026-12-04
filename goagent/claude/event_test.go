package claude

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
