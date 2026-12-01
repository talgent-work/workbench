//go:build integration

package dispatcher_test

import (
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	natsgo "github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/messagedelivery"
)

// A draft past 256 KiB is told no further: readers keep the text they hold
// until its recorded message replaces it, which still names the draft.
func TestADraftPastTheBoundIsToldNoFurther(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	manager := newNativeReplicas(t).replica("a", records, newDraftDelivery(t, records, nc))
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	held := strings.Repeat("a", 200<<10)
	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, held))
	reader.awaitText(t, "msg_1:0", held)
	execd.write(textDelta(0, strings.Repeat("b", 100<<10)), textDelta(0, " end"))
	require.Zero(t, len(reader.quiet(t, 300*time.Millisecond)), "a draft past the bound is told nothing more")

	execd.write(blockStop(0), assistantText("msg_1", held+"…"), blockStart(1, "tool_use"), blockStop(1), assistantToolUse("msg_1", "tool-1"))
	require.Eventually(t, func() bool { return len(records.assistantMessages()) == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "msg_1:0", records.assistantMessages()[0].GetMessage().GetDraftKey())
}

// failingConnection fails every NATS dial until healed.
type failingConnection struct {
	nc       *natsgo.Conn
	healed   atomic.Bool
	attempts atomic.Int32
}

func (c *failingConnection) Conn() (*natsgo.Conn, error) {
	c.attempts.Add(1)
	if !c.healed.Load() {
		return nil, errors.New("NATS unavailable")
	}
	return c.nc, nil
}

// A frame that could not be published is not counted as told: once
// publication recovers, readers are told the whole text again.
func TestAFailedFrameIsNotCountedAsTold(t *testing.T) {
	ctx := t.Context()
	nc := connectTestNATS(t)
	execd := newFakeExecd(t)
	execd.write(initialized)
	records := &nativeRecords{}
	conn := &failingConnection{nc: nc}
	delivery, err := messagedelivery.NewSink(records, records, records, messagedelivery.NewDraftNATSPublisher(conn), slog.Default())
	require.NoError(t, err)
	t.Cleanup(func() { _ = delivery.Close(t.Context()) })
	manager := newNativeReplicas(t).replica("a", records, delivery)
	target := command.ConnectExecution{WorkID: "drafts-" + uuid.NewString(), Endpoint: execd.server.URL, AccessToken: "fixture", ProcessID: "process", NativeSessionID: uuid.NewString()}
	reader := readDrafts(t, nc, target.WorkID)
	require.NoError(t, manager.Connect(ctx, target))

	execd.write(messageStart("msg_1"), blockStart(0, "text"), textDelta(0, "Hel"))
	require.Eventually(t, func() bool { return conn.attempts.Load() > 0 }, 5*time.Second, 10*time.Millisecond)
	conn.healed.Store(true)
	execd.write(textDelta(0, "lo"))
	reader.awaitText(t, "msg_1:0", "Hello")
}
