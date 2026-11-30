//go:build integration

package dispatcher_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"
	"time"
	"unicode/utf8"

	natsgo "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
	streamgatewaypublicv1 "github.com/talgent-work/contracts/gen/go/streamgateway/public/v1"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/messagedelivery"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
	"github.com/talgent-work/workbench/internal/testsupport/middlewaretest"
)

// natsConnection is a test NATS connection that the draft publisher dials.
type natsConnection struct{ nc *natsgo.Conn }

func (c natsConnection) Conn() (*natsgo.Conn, error) { return c.nc, nil }

func connectTestNATS(t *testing.T) *natsgo.Conn {
	t.Helper()
	nc, err := natsgo.Connect(middlewaretest.NATS(t))
	require.NoError(t, err)
	t.Cleanup(nc.Close)
	return nc
}

// newDraftDelivery delivers messages into records and publishes Message
// Drafts on NATS, as a Dispatcher replica does.
func newDraftDelivery(t *testing.T, records *nativeRecords, nc *natsgo.Conn) *messagedelivery.Sink {
	t.Helper()
	delivery, err := messagedelivery.NewSink(records, records, records, messagedelivery.NewDraftNATSPublisher(natsConnection{nc}), slog.Default())
	require.NoError(t, err)
	t.Cleanup(func() { _ = delivery.Close(t.Context()) })
	return delivery
}

// draftReader reads a Work's Message Draft frames as a reader keeps them: a
// frame at offset 0 replaces the text, a frame at the text's length appends,
// any other frame is ignored until the next frame at offset 0.
type draftReader struct {
	frames chan *natsgo.Msg
	seen   []*streamgatewaypublicv1.MessageDraftFrame
	texts  map[string]string
}

func readDrafts(t *testing.T, nc *natsgo.Conn, workID string) *draftReader {
	t.Helper()
	r := &draftReader{frames: make(chan *natsgo.Msg, 4096), texts: map[string]string{}}
	sub, err := nc.ChanSubscribe(pkgnats.WorkSubject(workID, pkgnats.WorkMessageDraftFrames), r.frames)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	require.NoError(t, nc.Flush())
	return r
}

// next reads one frame, or reports false when none arrives within wait.
func (r *draftReader) next(t *testing.T, wait time.Duration) (*streamgatewaypublicv1.MessageDraftFrame, bool) {
	t.Helper()
	select {
	case msg := <-r.frames:
		frame := &streamgatewaypublicv1.MessageDraftFrame{}
		require.NoError(t, protojson.Unmarshal(msg.Data, frame))
		r.seen = append(r.seen, frame)
		text := r.texts[frame.GetDraftKey()]
		switch {
		case frame.GetOffset() == 0:
			r.texts[frame.GetDraftKey()] = frame.GetText()
		case int(frame.GetOffset()) == utf8.RuneCountInString(text):
			r.texts[frame.GetDraftKey()] = text + frame.GetText()
		}
		return frame, true
	case <-time.After(wait):
		return nil, false
	}
}

// awaitText reads frames until the draft reads text.
func (r *draftReader) awaitText(t *testing.T, key, text string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for r.texts[key] != text {
		_, ok := r.next(t, time.Until(deadline))
		require.True(t, ok, "draft %s reads %q, want %q", key, r.texts[key], text)
	}
}

// quiet reads every frame published within wait.
func (r *draftReader) quiet(t *testing.T, wait time.Duration) []*streamgatewaypublicv1.MessageDraftFrame {
	t.Helper()
	var frames []*streamgatewaypublicv1.MessageDraftFrame
	for {
		frame, ok := r.next(t, wait)
		if !ok {
			return frames
		}
		frames = append(frames, frame)
	}
}

func quoted(text string) string {
	raw, _ := json.Marshal(text)
	return string(raw)
}

// streamed is a root stream_event of the Harness's partial messages; parent
// and agent attribute it to a SubAgent or an Agent Team member.
func streamed(event string, attribution ...string) string {
	parent := "null"
	agent := ""
	if len(attribution) > 0 {
		parent = quoted(attribution[0])
	}
	if len(attribution) > 1 {
		agent = `,"agent_id":` + quoted(attribution[1])
	}
	return `{"type":"stream_event","parent_tool_use_id":` + parent + agent + `,"event":` + event + `}`
}

func messageStart(id string, attribution ...string) string {
	return streamed(`{"type":"message_start","message":{"id":`+quoted(id)+`,"content":[]}}`, attribution...)
}

func blockStart(index int, kind string, attribution ...string) string {
	return streamed(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":%s}}`, index, quoted(kind)), attribution...)
}

func textDelta(index int, text string, attribution ...string) string {
	return streamed(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%s}}`, index, quoted(text)), attribution...)
}

// delta is a content block delta of another kind, such as thinking or a
// tool's input.
func delta(index int, kind, field, value string) string {
	return streamed(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":%s,%s:%s}}`, index, quoted(kind), quoted(field), quoted(value)))
}

func blockStop(index int) string {
	return streamed(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, index))
}

func messageStop() []string {
	return []string{streamed(`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`), streamed(`{"type":"message_stop"}`)}
}

// assistantText is the complete assistant message the Harness writes for a
// text block once it is generated.
func assistantText(id, text string) string {
	return `{"type":"assistant","parent_tool_use_id":null,"message":{"id":` + quoted(id) + `,"content":[{"type":"text","text":` + quoted(text) + `}]}}`
}

func assistantToolUse(id, toolID string) string {
	return `{"type":"assistant","parent_tool_use_id":null,"message":{"id":` + quoted(id) + `,"content":[{"type":"tool_use","id":` + quoted(toolID) + `,"name":"Bash","input":{"command":"ls"}}]}}`
}

func toolResult(toolID string) string {
	return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":` + quoted(toolID) + `,"content":"ok"}]}}`
}

func turnResult(subtype, text string) string {
	return `{"type":"result","subtype":` + quoted(subtype) + `,"result":` + quoted(text) + `}`
}

// assistantMessages are the stored assistant texts of a Work, in order.
func (r *nativeRecords) assistantMessages() []*dispatcherpublicv1.UnifiedMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	var messages []*dispatcherpublicv1.UnifiedMessage
	for _, message := range r.messages {
		if message.Kind == dispatcherpublicv1.UnifiedMessageKind_UNIFIED_MESSAGE_KIND_ASSISTANT {
			messages = append(messages, message)
		}
	}
	return messages
}
