//go:build integration

package dispatcher_test

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/dispatcher"
	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
	dispatcherredis "github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/redis"
)

// A replica handing the stream over mid-reply hands its Message Draft over
// too: the peer resumes at the exact position without replay, a reader's
// first frame from it holds the whole text, and the draft keeps streaming.
func TestHandoverKeepsStreamingTheMessageDraft(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	replicas := newNativeReplicas(t)
	records := &nativeRecords{}
	delivery := newDraftDelivery(t, records, nc)
	a := replicas.replica("a", records, delivery)
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	first := readDrafts(t, nc, target.WorkID)
	require.NoError(t, a.Connect(ctx, target))
	<-execd.attaches
	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Hello "))
	first.awaitText(t, "msg_1:0", "Hello ")

	// Subscribed before the handover, so the next frame this reader gets is
	// the peer's first: it attaches and tells the whole text at once.
	joining := readDrafts(t, nc, target.WorkID)
	replicas.replica("b", records, delivery)
	require.NoError(t, a.Shutdown(ctx))
	awaitResumption(t, execd, len(initialized)+1)
	execd.write(textDelta(0, "world"))
	frame, ok := joining.next(t, 5*time.Second)
	require.True(t, ok, "the peer keeps streaming the draft")
	require.Zero(t, frame.GetOffset(), "the peer's first frame holds the whole text")
	require.Contains(t, []string{"Hello ", "Hello world"}, frame.GetText())
	joining.awaitText(t, "msg_1:0", "Hello world")
	first.awaitText(t, "msg_1:0", "Hello world")

	execd.write(blockStop(0), assistantText("msg_1", "Hello world"), blockStart(1, "tool_use"), blockStop(1), assistantToolUse("msg_1", "tool-1"))
	require.Eventually(t, func() bool { return len(records.assistantMessages()) == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "msg_1:0", records.assistantMessages()[0].GetMessage().GetDraftKey())
}

// A survivor taking over from a snapshot taken mid-reply restores the Message
// Draft from it, replays what followed, and keeps streaming the whole text.
func TestTakeoverFromAMidDraftSnapshotKeepsStreaming(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	replicas := newNativeReplicas(t)
	records := &nativeRecords{}
	delivery := newDraftDelivery(t, records, nc)
	a := replicas.replica("a", records, delivery)
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	first := readDrafts(t, nc, target.WorkID)
	require.NoError(t, a.Connect(ctx, target))
	<-execd.attaches
	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Hello "))
	first.awaitText(t, "msg_1:0", "Hello ")

	// The handover snapshots mid-draft; b then crashes after reading more.
	crashing := replicas.client()
	b, err := dispatcher.NewNativeExecutions(http.DefaultClient, records, delivery, dispatcherredis.NewOwnership(crashing, "b", "127.0.0.1:0", fastTiming.TTL.Duration(), time.Hour), dispatcherredis.NewInputBuffer(crashing), fastTiming, slog.Default())
	require.NoError(t, err)
	require.NoError(t, b.Start(ctx))
	require.NoError(t, a.Shutdown(ctx))
	midDraft := awaitResumption(t, execd, len(initialized)+1)
	execd.write(textDelta(0, "world"))
	first.awaitText(t, "msg_1:0", "Hello world")

	// Subscribed before the crash: b may still tell a whole-text frame, and
	// the survivor tells the whole text as soon as it attaches.
	joining := readDrafts(t, nc, target.WorkID)
	replicas.replica("c", records, delivery)
	require.NoError(t, crashing.Close(), "replica b can no longer reach Redis")
	require.Equal(t, midDraft, awaitResumption(t, execd, len(initialized)+1), "the survivor replays from the mid-draft snapshot")
	execd.write(textDelta(0, "!"))
	frame, ok := joining.next(t, 5*time.Second)
	require.True(t, ok, "the survivor keeps streaming the draft")
	require.Zero(t, frame.GetOffset(), "the survivor's first frame holds the whole text")
	require.True(t, strings.HasPrefix(frame.GetText(), "Hello world"), "the restored draft keeps the text before the snapshot: %q", frame.GetText())
	joining.awaitText(t, "msg_1:0", "Hello world!")
}

// awaitResumption is the position the next replica attaches at, past the
// readiness boundary.
func awaitResumption(t *testing.T, execd *fakeExecd, after int) int64 {
	t.Helper()
	select {
	case offset := <-execd.attaches:
		require.Greater(t, offset, int64(after), "the stream resumes mid-draft")
		return offset
	case <-t.Context().Done():
		t.Fatal("no replica took the stream")
	case <-time.After(15 * time.Second):
		t.Fatal("no replica took the stream")
	}
	return 0
}

// A draft another replica told readers and that is discarded while the
// stream is replayed is told empty once the new owner catches up.
func TestDraftDiscardedDuringReplayIsToldEmpty(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	replicas := newNativeReplicas(t)
	records := &nativeRecords{}
	delivery := newDraftDelivery(t, records, nc)
	a := replicas.replica("a", records, delivery)
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, a.Connect(ctx, target))
	<-execd.attaches
	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Abandoned "))
	reader.awaitText(t, "msg_1:0", "Abandoned ")

	// No peer takes the stream; the retried request is read only as replay.
	require.NoError(t, a.Shutdown(ctx))
	execd.write(messageStart("msg_2"), blockStart(0, "text"), textDelta(0, "Retried"))
	b := replicas.replica("b", records, delivery)
	require.NoError(t, b.Connect(ctx, target))
	awaitResumption(t, execd, len(initialized)+1)
	reader.awaitEmptied(t, "msg_1:0")
}
