package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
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

// A Message Draft is the root Agent's assistant text, so a reader's Agent,
// kind and turn filters keep or drop it as they would its recorded message.
func TestMessageDraftsFollowTheReadersFilters(t *testing.T) {
	root, sub := "", "sub"
	assistant, result := dispatcherpublicv1.UnifiedMessageKind_UNIFIED_MESSAGE_KIND_ASSISTANT, dispatcherpublicv1.UnifiedMessageKind_UNIFIED_MESSAGE_KIND_RESULT
	for _, tc := range []struct {
		name    string
		request *streamgatewaypublicv1.WatchStreamRequest
		draft   *query.MessageDraft
		want    bool
	}{
		{"no filter", &streamgatewaypublicv1.WatchStreamRequest{}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"another Work", &streamgatewaypublicv1.WatchStreamRequest{}, &query.MessageDraft{AgentWorkID: "w2", TurnID: "t1"}, false},
		{"root Agent", &streamgatewaypublicv1.WatchStreamRequest{Agent: &root}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"a SubAgent", &streamgatewaypublicv1.WatchStreamRequest{Agent: &sub}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
		{"unattributed errors keep the Agent filter", &streamgatewaypublicv1.WatchStreamRequest{Agent: &sub, IncludeUnattributedErrors: true}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
		{"assistant kind", &streamgatewaypublicv1.WatchStreamRequest{Kinds: []dispatcherpublicv1.UnifiedMessageKind{assistant}}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"another kind", &streamgatewaypublicv1.WatchStreamRequest{Kinds: []dispatcherpublicv1.UnifiedMessageKind{result}}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
		{"same turn", &streamgatewaypublicv1.WatchStreamRequest{TurnIds: []string{"t1"}}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"another turn", &streamgatewaypublicv1.WatchStreamRequest{TurnIds: []string{"t2"}}, &query.MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := newFakeStream()
			client := watchClient(t, newTestApplication(&fakeStore{}, stream, slogDiscard(t)))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			tc.request.AgentWorkId = "w1"
			conn, err := watch(client.WatchStream(ctx, tc.request))
			require.NoError(t, err)
			defer conn.Close()
			receiveStart(t, conn)

			tc.draft.DraftKey = "msg_1:0"
			stream.publishDraft("w1", tc.draft)
			// A message the filters keep follows the draft, so the first frame
			// shows whether the draft was kept.
			marker := unifiedMessage("marker", "w1", time.Unix(2, 0))
			marker.Agent, marker.Kind, marker.TurnID = tc.request.Agent, "UNIFIED_MESSAGE_KIND_ASSISTANT", "t1"
			if len(tc.request.Kinds) > 0 {
				marker.Kind = tc.request.Kinds[0].String()
			}
			if len(tc.request.TurnIds) > 0 {
				marker.TurnID = tc.request.TurnIds[0]
			}
			stream.publish("w1", marker)
			require.True(t, conn.Receive(), "first frame: %v", conn.Err())
			if tc.want {
				require.Equal(t, "msg_1:0", conn.Msg().GetMessageDraft().GetDraftKey(), "got %v, want the draft", conn.Msg())
				require.True(t, conn.Receive(), "marker: %v", conn.Err())
			}
			require.Equal(t, "marker", conn.Msg().GetMessage().GetId(), "got %v, want the marker", conn.Msg())
		})
	}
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
