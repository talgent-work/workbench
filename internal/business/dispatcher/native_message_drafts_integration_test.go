//go:build integration

package dispatcher_test

import (
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/dispatcher"
	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
	dispatcherredis "github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/redis"
)

// The root Agent's text reaches live readers while it is generated: the first
// frame holds the whole text so far, later frames continue it at its length
// in Unicode code points, and the recorded message names the Message Draft it
// replaces. A final reply the Turn result repeats is still stored only once.
func TestRootTextStreamsAsAMessageDraft(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Hel"))
	reader.awaitText(t, "msg_1:0", "Hel")
	execd.write(textDelta(0, "lo, 世界"))
	reader.awaitText(t, "msg_1:0", "Hello, 世界")
	execd.write(textDelta(0, "!"))
	reader.awaitText(t, "msg_1:0", "Hello, 世界!")
	require.Zero(t, reader.seen[0].GetOffset(), "a reader's first frame holds the whole text so far")
	require.Equal(t, uint32(9), reader.seen[len(reader.seen)-1].GetOffset(), "a continuation starts at the text's length in code points")

	execd.write(blockStop(0), assistantText("msg_1", "Hello, 世界!"), blockStart(1, "tool_use"), blockStop(1), assistantToolUse("msg_1", "tool-1"))
	execd.write(messageStop()...)
	execd.write(toolResult("tool-1"), messageStart("msg_2"), blockStart(0, "text"), textDelta(0, "Done."))
	reader.awaitText(t, "msg_2:0", "Done.")
	execd.write(blockStop(0), assistantText("msg_2", "Done."))
	execd.write(messageStop()...)
	execd.write(turnResult("success", "Done."))
	require.Eventually(t, func() bool { return records.resultCount() == 1 }, 5*time.Second, 10*time.Millisecond)

	recorded := records.assistantMessages()
	require.Len(t, recorded, 1, "the final reply the Turn result repeats is stored once, as the result")
	require.Equal(t, "Hello, 世界!", recorded[0].GetMessage().GetContent()[0].GetText())
	require.Equal(t, "msg_1:0", recorded[0].GetMessage().GetDraftKey(), "the recorded message replaces its Message Draft")
	for _, frame := range reader.seen {
		require.Equal(t, target.WorkID, frame.GetAgentWorkId())
		require.Equal(t, recorded[0].GetTurnId(), frame.GetTurnId())
	}
}

// Only the root Agent's text streams: thinking, a tool's input, a SubAgent's
// and an Agent Team member's text tell readers nothing while generated.
func TestOnlyRootTextStreams(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	execd.write(messageStart("msg_1"), blockStart(0, "thinking"), delta(0, "thinking_delta", "thinking", "Let me think"), blockStop(0))
	execd.write(blockStart(1, "tool_use"), delta(1, "input_json_delta", "partial_json", `{"content":"a large Write"`), blockStop(1))
	execd.write(messageStart("msg_sub", "task-1"), blockStart(0, "text", "task-1"), textDelta(0, "SubAgent text", "task-1"))
	execd.write(messageStart("msg_member", "", "member-1"), blockStart(0, "text", "", "member-1"), textDelta(0, "Member text", "", "member-1"))
	execd.write(blockStart(2, "text"), textDelta(2, "Root text"))
	reader.awaitText(t, "msg_1:2", "Root text")
	for _, frame := range reader.seen {
		require.Equal(t, "msg_1:2", frame.GetDraftKey(), "only root text is a Message Draft")
	}
}

// Replayed output tells readers nothing: a reply the Harness finished before
// the stream was read again is only recorded, still naming its draft.
func TestReplayPublishesNoMessageDraft(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized, messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Earlier "), textDelta(0, "reply"), blockStop(0), assistantText("msg_1", "Earlier reply"))
	execd.write(messageStop()...)
	execd.write(turnResult("success", "Earlier reply, summarized"))
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))
	require.Eventually(t, func() bool { return records.resultCount() == 1 }, 5*time.Second, 10*time.Millisecond)

	execd.write(messageStart("msg_2"), blockStart(0, "text"), textDelta(0, "Live"))
	reader.awaitText(t, "msg_2:0", "Live")
	for _, frame := range reader.seen {
		require.Equal(t, "msg_2:0", frame.GetDraftKey(), "replayed output publishes nothing")
	}
	recorded := records.assistantMessages()
	require.Len(t, recorded, 1)
	require.Equal(t, "msg_1:0", recorded[0].GetMessage().GetDraftKey())
}

// A survivor taking over a crashed replica's stream rebuilds the draft by
// replay, and a reader's first frame from it holds the whole text so far.
func TestTakeoverTellsTheWholeMessageDraft(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	replicas := newNativeReplicas(t)
	records := &nativeRecords{}
	delivery := newDraftDelivery(t, records, nc)
	crashing := replicas.client()
	a, err := dispatcher.NewNativeExecutions(http.DefaultClient, records, delivery, dispatcherredis.NewOwnership(crashing, "a", "127.0.0.1:0", fastTiming.TTL.Duration(), time.Hour), dispatcherredis.NewInputBuffer(crashing), fastTiming, slog.Default())
	require.NoError(t, err)
	require.NoError(t, a.Start(ctx))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	first := readDrafts(t, nc, target.WorkID)
	require.NoError(t, a.Connect(ctx, target))
	<-execd.attaches
	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Hello "))
	first.awaitText(t, "msg_1:0", "Hello ")

	// Subscribed before the crash, so the next frame this reader gets is the
	// survivor's first: it attaches and tells the whole text at once.
	joining := readDrafts(t, nc, target.WorkID)
	replicas.replica("b", records, delivery)
	require.NoError(t, crashing.Close(), "replica a can no longer reach Redis")
	select {
	case resumedAt := <-execd.attaches:
		require.Positive(t, resumedAt, "the survivor replays from the readiness snapshot")
	case <-ctx.Done():
		t.Fatal("no survivor took the stream over")
	}
	execd.write(textDelta(0, "world"))
	frame, ok := joining.next(t, 5*time.Second)
	require.True(t, ok)
	require.Zero(t, frame.GetOffset(), "the survivor's first frame holds the whole text")
	require.Contains(t, []string{"Hello ", "Hello world"}, frame.GetText())
	joining.awaitText(t, "msg_1:0", "Hello world")
	first.awaitText(t, "msg_1:0", "Hello world")
}
