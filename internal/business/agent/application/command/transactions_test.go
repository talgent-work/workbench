package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// recordingWorks saves a Work without draining its events, as Agent's real
// repository does, so the use case's dispatch is what drains them.
type recordingWorks struct {
	domain.AgentWorkRepository
	saves int
	err   error
}

func (r *recordingWorks) Save(context.Context, *domain.AgentWork) error {
	if r.err != nil {
		return r.err
	}
	r.saves++
	return nil
}

func workWith(events ...domain.Event) *domain.AgentWork {
	work := &domain.AgentWork{ID: "work", Events: domain.NewEventCollection()}
	for _, e := range events {
		work.Events.Add(e)
	}
	return work
}

// A Work committed by a use case dispatches the events it recorded once, in
// the transaction of its save: they are kept only when it commits.
func TestACommittedWorkDispatchesItsEventsOnceWithItsSave(t *testing.T) {
	ctx := context.Background()
	tx := commandtest.NewTransactionsInMemory()
	works := &recordingWorks{}
	work := workWith(domain.WorkExecutionEnded{WorkID: "work"})

	require.NoError(t, command.CommitWork(ctx, tx, works, work))
	require.Equal(t, []domain.Event{domain.WorkExecutionEnded{WorkID: "work"}}, tx.Dispatched)
	require.NoError(t, command.CommitWork(ctx, tx, works, work))
	require.Len(t, tx.Dispatched, 1, "drained events are not dispatched again")
	require.NoError(t, command.CommitWork(ctx, tx, works, &domain.AgentWork{ID: "loaded"}), "a Work loaded without events dispatches none")
	require.Equal(t, 3, works.saves)

	tx.Err = errors.New("records not written")
	require.ErrorIs(t, command.CommitWork(ctx, tx, works, workWith(domain.WorkClosingEntered{WorkID: "work"})), tx.Err)
	tx.Err = nil
	works.err = domain.ErrConcurrentModification
	require.ErrorIs(t, command.CommitWork(ctx, tx, works, workWith(domain.WorkClosingEntered{WorkID: "work"})), domain.ErrConcurrentModification)
	require.Len(t, tx.Dispatched, 1, "a save that failed, or whose events failed, keeps none of them")
}

// A save and the dispatch of its events share the transaction a use case
// opens: a later step that fails rolls the events back with the save.
func TestAUseCaseThatFailsAfterItsSaveKeepsNoEvents(t *testing.T) {
	ctx := context.Background()
	tx := commandtest.NewTransactionsInMemory()
	later := errors.New("later step failed")
	err := tx.Within(ctx, func(ctx context.Context) error {
		if err := command.SaveWork(ctx, tx, &recordingWorks{}, workWith(domain.WorkExecutionEnded{WorkID: "work"})); err != nil {
			return err
		}
		return later
	})
	require.ErrorIs(t, err, later)
	require.Empty(t, tx.Dispatched)
}

// A use case that lost a concurrent change tries again in a transaction of
// its own; joined to a caller's transaction it runs once, leaving the retry
// to the caller, since its snapshot would only lose again.
func TestAConflictIsRetriedOnlyInATransactionOfItsOwn(t *testing.T) {
	ctx := context.Background()
	tx := commandtest.NewTransactionsInMemory()
	runs := 0
	conflicting := func(context.Context) error {
		runs++
		return domain.ErrConcurrentModification
	}
	require.ErrorIs(t, command.RetryConflicts(ctx, tx, 3, conflicting), domain.ErrConcurrentModification)
	require.Equal(t, 3, runs)

	runs = 0
	err := tx.Within(ctx, func(ctx context.Context) error { return command.RetryConflicts(ctx, tx, 3, conflicting) })
	require.ErrorIs(t, err, domain.ErrConcurrentModification)
	require.Equal(t, 1, runs)

	runs = 0
	require.NoError(t, command.RetryConflicts(ctx, tx, 3, func(context.Context) error {
		if runs++; runs < 2 {
			return domain.ErrConcurrentModification
		}
		return nil
	}))
	require.Equal(t, 2, runs)
}
