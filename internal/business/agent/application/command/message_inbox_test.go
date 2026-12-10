package command_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// conflictingWorks loses the next Conflicts saves of a Work to a concurrent
// change, and counts every save tried.
type conflictingWorks struct {
	domain.AgentWorkRepository
	conflicts int
	tried     int
}

func (w *conflictingWorks) Save(ctx context.Context, work *domain.AgentWork) error {
	w.tried++
	if w.conflicts > 0 {
		w.conflicts--
		return domain.ErrConcurrentModification
	}
	return w.AgentWorkRepository.Save(ctx, work)
}

// inboxReach is the Computer reach of the world's Work applying its messages
// in an Inbox whose effects run in transactions, with the Work's saves going
// through works.
func inboxReach(w *world, place command.ComputerPort, works domain.AgentWorkRepository) (*command.ComputerReachHandler, *commandtest.Inbox) {
	tx := commandtest.NewTransactionsInMemory()
	inbox := &commandtest.Inbox{Tx: tx}
	return command.NewComputerReachHandler(time.Now, works, place, computerWorks{id: w.work().ID}, w.executions, w.coordination, w.harness, nil, tx, inbox), inbox
}

// A reach message changes its Works in one Inbox transaction: a Work changed
// concurrently is not retried inside it, whose snapshot would only lose
// again, but rolls the message back to be applied whole in a new one; a
// message applied is not applied again, and one that keeps losing is
// returned for the consumer's retry.
func TestAReachMessageThatLosesAConcurrentChangeIsAppliedAgainWhole(t *testing.T) {
	ctx := context.Background()
	w := managedWorking(t)
	works := &conflictingWorks{AgentWorkRepository: w.works, conflicts: 1}
	lost := time.Now()
	place := &presencePlace{description: command.ComputerDescription{Managed: true, UnreachableSince: lost}}
	reach, inbox := inboxReach(w, place, works)

	require.NoError(t, reach.PresenceChanged(ctx, "unreachable", w.work().ComputerID))
	require.Equal(t, 2, inbox.Runs, "the lost attempt is rolled back and the message applied again")
	require.Equal(t, 2, works.tried, "each transaction tries the Work once")
	require.Equal(t, lost.UTC(), w.works.session.DisconnectedSince)

	require.NoError(t, reach.PresenceChanged(ctx, "unreachable", w.work().ComputerID))
	require.Equal(t, 2, inbox.Runs, "a message applied is not applied again")

	place.description = command.ComputerDescription{Managed: true, Reachable: true}
	works.conflicts = 10
	require.ErrorIs(t, reach.PresenceChanged(ctx, "reachable", w.work().ComputerID), domain.ErrConcurrentModification)
	require.Equal(t, 5, inbox.Runs, "a bounded number of transactions, then the consumer retries")
	require.True(t, w.works.session.Disconnected(), "nothing of the lost message is kept")
}

// Computer Removed loses its Works' environments in one Inbox transaction,
// applied again whole when an execution changed concurrently.
func TestAComputerRemovalThatLosesAConcurrentChangeIsAppliedAgainWhole(t *testing.T) {
	ctx := context.Background()
	w := managedWorking(t)
	place := &presencePlace{description: command.ComputerDescription{Managed: true, Removed: true}}
	reach, inbox := inboxReach(w, place, w.works)
	w.executions.Conflicts = 1

	require.NoError(t, reach.ComputerRemoved(ctx, "removed", w.work().ComputerID))
	require.Equal(t, 2, inbox.Runs, "the lost attempt is rolled back and the message applied again")
	require.Equal(t, domain.WorkFailed, w.works.session.State)
	require.NoError(t, reach.ComputerRemoved(ctx, "removed", w.work().ComputerID))
	require.Equal(t, 2, inbox.Runs, "a message applied is not applied again")
}
