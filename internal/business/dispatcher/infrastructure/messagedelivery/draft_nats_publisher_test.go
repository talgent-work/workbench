package messagedelivery

import (
	"context"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	streamgatewaypublicv1 "github.com/talgent-work/contracts/gen/go/streamgateway/public/v1"
)

// A Draft reaches the Work's live readers as a Message Draft frame.
func TestDraftNATSPublisher_PublishesTheDraftAsAFrame(t *testing.T) {
	srv := runTestNATSServer(t)
	nc := mustTestNATSConn(t, srv)
	publisher := NewDraftNATSPublisher(&staticConnector{nc: nc})

	msgCh := make(chan *natsgo.Msg, 1)
	sub, err := nc.ChanSubscribe(draftSubject("work-1"), msgCh)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	require.NoError(t, nc.Flush())

	require.NoError(t, publisher.PublishDraft(context.Background(), Draft{AgentWorkID: "work-1", TurnID: "turn-1", Key: "draft-1", Offset: 3, Text: "lo"}))

	var raw *natsgo.Msg
	select {
	case raw = <-msgCh:
	case <-time.After(time.Second):
		t.Fatal("draft was not published")
	}
	var got streamgatewaypublicv1.MessageDraftFrame
	require.NoError(t, protojson.Unmarshal(raw.Data, &got))
	require.Equal(t, "work-1", got.GetAgentWorkId())
	require.Equal(t, "turn-1", got.GetTurnId())
	require.Equal(t, "draft-1", got.GetDraftKey())
	require.Equal(t, uint32(3), got.GetOffset())
	require.Equal(t, "lo", got.GetText())
}
