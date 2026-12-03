package claude

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplyBlocksGoBackUnchanged(t *testing.T) {
	// A reply's content, with a block kind we don't read: Claude's
	// thinking, whose signature must come back exactly as it was sent.
	content := `[
        {"type": "thinking", "thinking": "", "signature": "c2lnbmF0dXJl"},
        {"type": "text", "text": "Paris."}
    ]`
	var blocks []ContentBlock
	require.NoError(t, json.Unmarshal([]byte(content), &blocks))

	// Send them back as an assistant message, with a block we built.
	sent, err := json.Marshal([]Message{
		{Role: RoleAssistant, Content: blocks},
		{Role: RoleUser, Content: []ContentBlock{TextBlock("And its population?")}},
	})
	require.NoError(t, err)

	assert.Equal(t, "Paris.", blocks[1].Text) // we still read what we know
	assert.JSONEq(t, `[
        {"role": "assistant", "content": `+content+`},
        {"role": "user", "content": [{"type": "text", "text": "And its population?"}]}
    ]`, string(sent))
}
