package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	streamgatewaypublicv1 "github.com/talgent-work/contracts/gen/go/streamgateway/public/v1"
	"github.com/talgent-work/workbench/internal/business/streamgateway/application/query"
)

// A Message Draft published for the Work reaches its reader as message_draft,
// text and offset unchanged.
func TestWatchStreamRelaysMessageDrafts(t *testing.T) {
	stream := newFakeStream()
	client := watchClient(t, newTestApplication(&fakeStore{}, stream, slogDiscard(t)))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	conn := openWatch(t, client, ctx, "w1")
	receiveStart(t, conn)
	stream.publishDraft("w1", &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1", DraftKey: "msg_1:0", Offset: 5, Text: " wörld"})
	require.True(t, conn.Receive(), "draft: %v", conn.Err())
	want := &streamgatewaypublicv1.MessageDraftFrame{AgentWorkId: "w1", TurnId: "t1", DraftKey: "msg_1:0", Offset: 5, Text: " wörld"}
	require.True(t, proto.Equal(want, conn.Msg().GetMessageDraft()), "got %v, want %v", conn.Msg(), want)
}

// A revoked Work Share ends that reader's Message Drafts with its stream;
// readers who keep access keep receiving them.
func TestRevokedWorkShareEndsMessageDraftsForThatReaderOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	live, _, client := newAccessServer(t)
	revoked := watchAs(t, client, ctx, "reader", "")
	defer revoked.Close()
	kept := watchAs(t, client, ctx, "owner", "")
	defer kept.Close()
	receiveStart(t, revoked)
	receiveStart(t, kept)

	live.publishAccess("w1", &query.WorkAccessPayload{RevokedReaderID: "reader"})
	live.publishDraft("w1", &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1", DraftKey: "msg_1:0", Text: "Hello"})
	requireWithdrawn(t, revoked)
	require.True(t, kept.Receive(), "other readers keep reading: %v", kept.Err())
	require.Equal(t, "Hello", kept.Msg().GetMessageDraft().GetText())
}
