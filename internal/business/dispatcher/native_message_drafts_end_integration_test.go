//go:build integration

package dispatcher_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
)

// awaitEmptied reads frames until the draft is told empty, which a reader
// filtered to assistant text sees as the only end of a draft no message
// replaces.
func (r *draftReader) awaitEmptied(t *testing.T, key string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		frame, ok := r.next(t, time.Until(deadline))
		require.True(t, ok, "draft %s is never told empty", key)
		if frame.GetDraftKey() == key && frame.GetOffset() == 0 && frame.GetText() == "" {
			return
		}
	}
}

// A cancelled Turn's result ends a draft the Harness recorded nothing for:
// readers are told it empty, as no message will replace it.
func TestTurnResultEmptiesAnUnrecordedDraft(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Never recorded"))
	reader.awaitText(t, "msg_1:0", "Never recorded")
	execd.write(`{"type":"result","subtype":"error_during_execution","is_error":true,"terminal_reason":"aborted_streaming","result":""}`)
	reader.awaitEmptied(t, "msg_1:0")
}

// A final reply the Turn result repeats is stored only as the result, so its
// draft is told empty rather than left to a recorded message that never comes.
func TestRepeatedFinalReplyEmptiesItsDraft(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Done."))
	reader.awaitText(t, "msg_1:0", "Done.")
	execd.write(blockStop(0), assistantText("msg_1", "Done."))
	execd.write(messageStop()...)
	execd.write(turnResult("success", "Done."))
	reader.awaitEmptied(t, "msg_1:0")
	require.Empty(t, records.assistantMessages(), "the repeated reply is stored only as the result")
}

// A process exiting mid-reply leaves no fragment: its draft is told empty.
func TestExitEmptiesTheDraftBeingGenerated(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Cut off mid"))
	reader.awaitText(t, "msg_1:0", "Cut off mid")
	execd.exit(1)
	reader.awaitEmptied(t, "msg_1:0")
}
