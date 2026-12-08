package command

import (
	"context"
	"errors"

	"github.com/go-jimu/components/transaction"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// Transactions is Agent's database as its use cases commit to it. A use case
// owns its transaction: it loads, changes and saves its Roots and dispatches
// the events they recorded in one Within, so a change and the Outbox records
// of its events commit or roll back together.
type Transactions interface {
	// Within runs fn in a transaction of Agent's database, or in the one ctx
	// already carries, such as the transaction in which an Inbox applies a
	// message.
	Within(ctx context.Context, fn func(context.Context) error) error
	// Dispatch dispatches events in the transaction ctx carries; outside one
	// it fails.
	Dispatch(ctx context.Context, events ...domain.Event) error
}

// SaveWork saves a Work and dispatches the events it recorded, in the
// transaction ctx carries.
func SaveWork(ctx context.Context, tx Transactions, works domain.AgentWorkRepository, work *domain.AgentWork) error {
	if err := works.Save(ctx, work); err != nil {
		return err
	}
	return dispatchRecorded(ctx, tx, work.Events)
}

// SaveExecution saves an execution and dispatches the events it recorded,
// in the transaction ctx carries.
func SaveExecution(ctx context.Context, tx Transactions, executions domain.AgentExecutionRepository, execution *domain.AgentExecution) error {
	if err := executions.Save(ctx, execution); err != nil {
		return err
	}
	return dispatchRecorded(ctx, tx, execution.Events)
}

// CommitWork saves a Work and dispatches its events in one transaction, or in
// the one ctx already carries; for a use case whose load and other steps,
// such as a call to another service, stay outside it.
func CommitWork(ctx context.Context, tx Transactions, works domain.AgentWorkRepository, work *domain.AgentWork) error {
	return tx.Within(ctx, func(ctx context.Context) error { return SaveWork(ctx, tx, works, work) })
}

// CommitExecution saves an execution and dispatches its events in one
// transaction, or in the one ctx already carries.
func CommitExecution(ctx context.Context, tx Transactions, executions domain.AgentExecutionRepository, execution *domain.AgentExecution) error {
	return tx.Within(ctx, func(ctx context.Context) error { return SaveExecution(ctx, tx, executions, execution) })
}

func dispatchRecorded(ctx context.Context, tx Transactions, recorded domain.EventCollection) error {
	if recorded == nil || recorded.Len() == 0 {
		return nil
	}
	return tx.Dispatch(ctx, recorded.Drain()...)
}

// commitSettlements commits settlements no change of a Work carries, such as
// one of an exiting process or of an input a closing Work dropped, together
// in a transaction; each is then published to the caller that delivered the
// input, after commit, until the broker accepts it.
func commitSettlements(ctx context.Context, tx Transactions, settled ...domain.InputSettled) error {
	if len(settled) == 0 {
		return nil
	}
	events := make([]domain.Event, 0, len(settled))
	for _, s := range settled {
		events = append(events, s)
	}
	return tx.Within(ctx, func(ctx context.Context) error { return tx.Dispatch(ctx, events...) })
}

// RetryConflicts runs attempt, each run in a transaction of its own, until it
// no longer loses a concurrent change of a Root, at most attempts times, and
// returns the last result. Joined to a caller's transaction it runs attempt
// once: a retry there would read the snapshot that lost, so the conflict goes
// back to the caller, whose own retry begins a new transaction.
func RetryConflicts(ctx context.Context, tx Transactions, attempts int, attempt func(context.Context) error) error {
	if transaction.InTransaction(ctx) {
		attempts = 1
	}
	var err error
	for range max(attempts, 1) {
		if err = tx.Within(ctx, attempt); !errors.Is(err, domain.ErrConcurrentModification) {
			return err
		}
	}
	return err
}
