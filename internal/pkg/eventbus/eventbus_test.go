package eventbus

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	"github.com/stretchr/testify/require"
)

type workClosed struct{}

func (workClosed) Kind() event.Kind { return "agent.work_closed" }

// Each run of a must-run handler is logged at Debug with its event, its
// handler, the time it took and its error, which goes back to the Relay
// unchanged.
func TestEachHandlerRunIsLogged(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	failure := errors.New("queue unreachable")
	handler, err := outbox.NewHandler("agent.wake-recovery", func(context.Context, workClosed) error { return failure }, Logged(logger, "agent.wake-recovery"))
	require.NoError(t, err)

	require.ErrorIs(t, handler.Handle(context.Background(), workClosed{}), failure)
	require.Contains(t, logs.String(), `level=DEBUG msg="domain event handled"`)
	require.Contains(t, logs.String(), "event_kind=agent.work_closed")
	require.Contains(t, logs.String(), "event_handler=agent.wake-recovery")
	require.Contains(t, logs.String(), "elapsed_ms=")
	require.Contains(t, logs.String(), "queue unreachable")
}
