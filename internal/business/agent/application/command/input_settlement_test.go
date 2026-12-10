package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/testsupport/eventtest"
)

// A settled input is reported to whoever delivered it, by its identity and
// with its outcome: with the Work's change it brings, or on its own for an
// exiting process. A settled reply is no input's settlement, and a report
// that fails fails the feedback, which is retried.
func TestASettledInputIsReportedWithItsOutcome(t *testing.T) {
	ctx := context.Background()
	_, w := runningMessagingWorld(t, "work")
	sessions := w.works
	input := command.ExecutionInput{ID: uuid.NewString(), Text: "Patrol Round"}
	buffer := &commandtest.InputBuffer{Inputs: []command.ExecutionInput{input}}
	w.harness.InputBuffer = buffer
	settlements := w.settlements
	handler := w.feedback()

	buffer.Settle(input.ID)
	require.NoError(t, handler.Handle(ctx, command.ExecutionFeedback{Kind: command.InputSettled, WorkID: sessions.session.ID, ProcessID: "process", InputID: input.ID, InputOutcome: domain.InputAbandoned}))
	require.Equal(t, []domain.Event{domain.InputSettled{WorkID: sessions.session.ID, InputID: input.ID, Outcome: domain.InputAbandoned}}, settledOf(t, sessions.recorded), "the settlement commits with the Work")
	require.Empty(t, settlements.Settled())

	require.NoError(t, handler.Handle(ctx, command.ExecutionFeedback{Kind: command.InputSettled, WorkID: sessions.session.ID, ProcessID: "process", InputID: "interaction"}))
	require.Len(t, settledOf(t, sessions.recorded), 1, "a reply's settlement is not reported")

	require.NoError(t, handler.Handle(ctx, command.ExecutionFeedback{Kind: command.InputSettled, WorkID: sessions.session.ID, ProcessID: "exited-process", InputID: "earlier", InputOutcome: domain.InputAbandoned}))
	require.Len(t, settlements.Settled(), 1, "an exiting process's settlement is still reported, on its own")
	require.Equal(t, domain.InputSettled{WorkID: sessions.session.ID, InputID: "earlier", Outcome: domain.InputAbandoned}, eventtest.One(t, settlements.Settled()[0]))

	settlements.Err = errors.New("records not written")
	require.ErrorIs(t, handler.Handle(ctx, command.ExecutionFeedback{Kind: command.InputSettled, WorkID: sessions.session.ID, ProcessID: "exited-process", InputID: "later", InputOutcome: domain.InputCompleted}), settlements.Err)
}

// A closing Work's buffered inputs are dropped and each is reported as
// dropped once.
func TestClosingReportsTheInputsItDropped(t *testing.T) {
	ctx := context.Background()
	_, sessions := runningMessagingSession(t)
	sessions.session.State = domain.WorkClosing
	sessions.session.CloseRequestReference = "close"
	first, second := command.ExecutionInput{ID: uuid.NewString(), Text: "one"}, command.ExecutionInput{ID: uuid.NewString(), Text: "two"}
	buffer := &commandtest.InputBuffer{Inputs: []command.ExecutionInput{first, second}}
	settlements := commandtest.NewTransactions()
	harness := commandtest.NewHarness()
	harness.InputBuffer = buffer
	recover := command.NewRecoverWorkHandler(time.Now, sessions, harness, command.NewInputAcceptance(sessions, harness, commandtest.NewTransactions()), settlements, nil)

	settlements.Err = errors.New("records not written")
	require.ErrorIs(t, recover.Handle(ctx, sessions.session.ID), settlements.Err)
	require.Zero(t, buffer.Dropped, "a failed report keeps the buffer, so the retry reports again")
	settlements.Err = nil

	require.NoError(t, recover.Handle(ctx, sessions.session.ID))
	require.Equal(t, 1, buffer.Dropped)
	require.Len(t, settlements.Settled(), 2)
	for i, input := range []command.ExecutionInput{first, second} {
		require.Equal(t, input.ID, settlements.Settled()[i].InputID)
		require.Equal(t, domain.InputDropped, settlements.Settled()[i].Outcome)
	}
	require.NoError(t, recover.Handle(ctx, sessions.session.ID))
	require.Len(t, settlements.Settled(), 2, "a repeated drop reports nothing more")
}

// settledOf checks the settlements among committed events and returns them
// without their EventID and OccurredAt.
func settledOf(t *testing.T, committed []domain.Event) []domain.Event {
	t.Helper()
	var settled []domain.Event
	for _, event := range committed {
		if _, ok := event.(domain.InputSettled); ok {
			settled = append(settled, event)
		}
	}
	return eventtest.Named(t, settled)
}
