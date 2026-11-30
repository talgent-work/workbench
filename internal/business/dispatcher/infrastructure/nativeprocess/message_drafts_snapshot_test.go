package nativeprocess

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
)

func nativeLine(t *testing.T, line string) *Message {
	t.Helper()
	var message Message
	require.NoError(t, json.Unmarshal([]byte(line), &message))
	return &message
}

func textDraftDelta(text string) string {
	raw, _ := json.Marshal(text)
	return `{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + string(raw) + `}}}`
}

// The snapshot keeps the drafts being generated, but bounds their text: a
// draft past the bound resumes without its text, tells readers nothing more,
// and still names its recorded message. Another process inherits no draft.
func TestSnapshotBoundsMessageDraftText(t *testing.T) {
	binding := command.ConnectExecution{WorkID: "work", ProcessID: "process", NativeSessionID: "session"}
	state := NewProtocolState()
	for _, line := range []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_1"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text"}}}`,
		textDraftDelta("Short"),
	} {
		state.Drafts.Observe(nativeLine(t, line), "turn")
	}

	raw, err := EncodeSnapshot(binding, state)
	require.NoError(t, err)
	restored, err := RestoreState(binding, raw)
	require.NoError(t, err)
	require.Equal(t, "Short", restored.Drafts.Live()[0].Text())
	require.True(t, restored.Drafts.Observe(nativeLine(t, textDraftDelta(" and more")), "turn"), "the restored draft keeps going")
	require.Equal(t, "Short and more", restored.Drafts.Live()[0].Text())

	state.Drafts.Observe(nativeLine(t, textDraftDelta(strings.Repeat("x", draftSnapshotBytes))), "turn")
	raw, err = EncodeSnapshot(binding, state)
	require.NoError(t, err)
	require.Less(t, len(raw), draftSnapshotBytes, "the snapshot drops text past the bound")
	restored, err = RestoreState(binding, raw)
	require.NoError(t, err)
	draft := restored.Drafts.Live()[0]
	require.True(t, draft.Untold())
	require.False(t, restored.Drafts.Observe(nativeLine(t, textDraftDelta("!")), "turn"), "readers are told nothing more of it")
	recorded := []*dispatcherpublicv1.UnifiedMessage{{Kind: dispatcherpublicv1.UnifiedMessageKind_UNIFIED_MESSAGE_KIND_ASSISTANT, Payload: &dispatcherpublicv1.UnifiedMessage_Message{Message: &dispatcherpublicv1.MessagePayload{}}}}
	restored.Drafts.Record(nativeLine(t, `{"type":"assistant","message":{"id":"msg_1","content":[{"type":"text","text":"long"}]}}`), recorded)
	require.Equal(t, "msg_1:0", recorded[0].GetMessage().GetDraftKey(), "its recorded message still replaces it")

	other, err := RestoreState(command.ConnectExecution{WorkID: "work", ProcessID: "next", NativeSessionID: "session"}, raw)
	require.NoError(t, err)
	require.Empty(t, other.Drafts.Live(), "a later process of the Session inherits no draft")
}
