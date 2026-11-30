//go:build integration

package dispatcher_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
)

// A model message the Harness abandons for a retried request is replaced: its
// Message Draft is told empty once, and only the retried reply is recorded.
func TestRetriedModelMessageDiscardsTheEarlierDraft(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "An abandoned answ"))
	reader.awaitText(t, "msg_1:0", "An abandoned answ")
	execd.write(messageStart("msg_2"), blockStart(0, "text"), textDelta(0, "The retried answer"))
	reader.awaitText(t, "msg_2:0", "The retried answer")
	execd.write(blockStop(0), assistantText("msg_2", "The retried answer"), blockStart(1, "tool_use"), blockStop(1), assistantToolUse("msg_2", "tool-1"))
	require.Eventually(t, func() bool { return len(records.assistantMessages()) == 1 }, 5*time.Second, 10*time.Millisecond)

	var discarded []string
	for index, frame := range reader.seen {
		if frame.GetDraftKey() != "msg_1:0" || frame.GetOffset() != 0 || frame.GetText() != "" {
			continue
		}
		discarded = append(discarded, frame.GetDraftKey())
		for _, later := range reader.seen[index+1:] {
			require.NotEqual(t, "msg_1:0", later.GetDraftKey(), "a discarded draft is told nothing more")
		}
	}
	require.Equal(t, []string{"msg_1:0"}, discarded, "readers are told once that the abandoned draft is gone")
	recorded := records.assistantMessages()
	require.Equal(t, "The retried answer", recorded[0].GetMessage().GetContent()[0].GetText())
	require.Equal(t, "msg_2:0", recorded[0].GetMessage().GetDraftKey())
}

// Cancel Turn: text the Harness records when it stops keeps naming its
// draft; a draft it records nothing for is only ended by the Turn's result.
func TestCancelledTurnKeepsOnlyRecordedText(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	aborted := `{"type":"result","subtype":"error_during_execution","is_error":true,"terminal_reason":"aborted_streaming","result":""}`
	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Never recorded"))
	reader.awaitText(t, "msg_1:0", "Never recorded")
	execd.write(aborted)
	require.Eventually(t, func() bool { return records.resultCount() == 1 }, 5*time.Second, 10*time.Millisecond)

	execd.write(messageStart("msg_2"), blockStart(0, "text"), textDelta(0, "Kept when stop"))
	reader.awaitText(t, "msg_2:0", "Kept when stop")
	execd.write(`{"type":"assistant","parent_tool_use_id":null,"isAbortedMidStream":true,"message":{"id":"msg_2","content":[{"type":"text","text":"Kept when stop"}]}}`, aborted)
	require.Eventually(t, func() bool { return records.resultCount() == 2 }, 5*time.Second, 10*time.Millisecond)

	recorded := records.assistantMessages()
	require.Len(t, recorded, 1, "a draft the Harness recorded nothing for is never stored")
	require.Equal(t, "Kept when stop", recorded[0].GetMessage().GetContent()[0].GetText())
	require.Equal(t, "msg_2:0", recorded[0].GetMessage().GetDraftKey())
	records.mu.Lock()
	defer records.mu.Unlock()
	for _, message := range records.messages {
		if message.GetResult() != nil {
			require.Equal(t, dispatcherpublicv1.ResultStatus_RESULT_STATUS_INTERRUPTED, message.GetResult().GetStatus())
		}
	}
}

// Deltas are coalesced: a burst of them reaches readers as a few frames that
// still add up to the whole text.
func TestMessageDraftFramesAreCoalesced(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	lines := []string{messageStart("msg_1"), blockStart(0, "text")}
	text := ""
	for i := range 500 {
		word := fmt.Sprintf("w%d ", i)
		lines = append(lines, textDelta(0, word))
		text += word
	}
	execd.write(lines...)
	reader.awaitText(t, "msg_1:0", text)
	require.Less(t, len(reader.seen), 50, "500 deltas are coalesced into a few frames")
}

// A reader that joins while the draft grows, or misses frames, holds its
// whole text within about a second: the draft is told whole again.
func TestAGrowingDraftIsToldWholeEverySecond(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	first := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))
	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Start."))
	first.awaitText(t, "msg_1:0", "Start.")

	joining := readDrafts(t, nc, target.WorkID)
	generating, done := context.WithCancel(ctx)
	defer done()
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-generating.Done():
				return
			case <-ticker.C:
				execd.write(textDelta(0, " more"))
			}
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		frame, ok := joining.next(t, time.Until(deadline))
		require.True(t, ok, "a growing draft is told whole again")
		if frame.GetOffset() == 0 {
			require.True(t, strings.HasPrefix(frame.GetText(), "Start. more"))
			break
		}
	}
}
