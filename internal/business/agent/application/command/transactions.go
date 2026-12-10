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
	return DispatchRecorded(ctx, tx, work.Events)
}

// SaveExecution saves an execution and dispatches the events it recorded,
// in the transaction ctx carries.
func SaveExecution(ctx context.Context, tx Transactions, executions domain.AgentExecutionRepository, execution *domain.AgentExecution) error {
	if err := executions.Save(ctx, execution); err != nil {
		return err
	}
	return DispatchRecorded(ctx, tx, execution.Events)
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

// DispatchRecorded dispatches the events a Root recorded, in the transaction
// ctx carries, and leaves none recorded.
func DispatchRecorded(ctx context.Context, tx Transactions, recorded domain.EventCollection) error {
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

// conflictAttempts is how many times a use case tries a change of one Root
// that may lose a concurrent change: attempts on its own, each reloading
// the Root, and once joined to a caller's transaction, whose snapshot would
// only lose again, so the conflict goes back to the caller.
func conflictAttempts(ctx context.Context, attempts int) int {
	if transaction.InTransaction(ctx) {
		return 1
	}
	return max(attempts, 1)
}

// ApplyMessage applies an Integration Message once per consumer, each
// attempt in an Inbox transaction of its own: fn's changes, the Roots it
// changes on the way included, commit together with the Inbox record, and a
// message already applied runs nothing. An attempt that lost a concurrent
// change rolls back whole and is tried again on what committed meanwhile, at
// most attempts times; then the conflict is returned for the consumer to
// retry the message.
func ApplyMessage(ctx context.Context, inbox MessageInbox, consumer, messageID string, attempts int, fn func(context.Context) error) error {
	var err error
	for range max(attempts, 1) {
		if _, err = inbox.Within(ctx, consumer, messageID, fn); !errors.Is(err, domain.ErrConcurrentModification) {
			return err
		}
	}
	return err
}

// RetryConflicts runs attempt, each run in a transaction of its own, until it
// no longer loses a concurrent change of a Root, at most attempts times, and
// returns the last result. Joined to a caller's transaction it runs attempt
// once: a retry there would read the snapshot that lost, so the conflict goes
// back to the caller, whose own retry begins a new transaction.
func RetryConflicts(ctx context.Context, tx Transactions, attempts int, attempt func(context.Context) error) error {
	var err error
	for range conflictAttempts(ctx, attempts) {
		if err = tx.Within(ctx, attempt); !errors.Is(err, domain.ErrConcurrentModification) {
			return err
		}
	}
	return err
}
