package commandtest

import (
	"context"
	"sync"

	"github.com/go-jimu/components/transaction"
	"github.com/go-jimu/components/transaction/transactiontest"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// Transactions stands in for Agent's database as its use cases commit to it,
// keeping the events dispatched. Built by NewTransactions it opens no
// transaction, so repositories write on their own; built on a Manager it
// runs each Within in a transaction of it and keeps the events of the
// transactions that committed only. A test may fail every dispatch with Err.
type Transactions struct {
	mu      sync.Mutex
	manager *transaction.Manager
	// Dispatched are the events of every committed transaction, in order.
	Dispatched []domain.Event
	// Err fails every dispatch while set.
	Err error
}

// NewTransactions returns Transactions that open no transaction.
func NewTransactions() *Transactions { return &Transactions{} }

// NewTransactionsOn returns Transactions on manager, such as a real
// database's.
func NewTransactionsOn(manager *transaction.Manager) *Transactions {
	return &Transactions{manager: manager}
}

// NewTransactionsInMemory returns Transactions on an in-memory transaction
// driver, for a test of what a use case commits or rolls back.
func NewTransactionsInMemory() *Transactions {
	manager, err := transaction.NewManager(&transactiontest.Driver{})
	if err != nil {
		panic(err)
	}
	return NewTransactionsOn(manager)
}

func (t *Transactions) Within(ctx context.Context, fn func(context.Context) error) error {
	if t.manager == nil {
		return fn(ctx)
	}
	return t.manager.WithinOrJoin(ctx, fn)
}

func (t *Transactions) Dispatch(ctx context.Context, events ...domain.Event) error {
	t.mu.Lock()
	err := t.Err
	t.mu.Unlock()
	if err != nil {
		return err
	}
	keep := func(context.Context) {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.Dispatched = append(t.Dispatched, events...)
	}
	if !transaction.InTransaction(ctx) {
		keep(ctx)
		return nil
	}
	return transaction.AfterCommit(ctx, keep)
}

// Settled are the settlements among the dispatched events.
func (t *Transactions) Settled() []domain.InputSettled {
	t.mu.Lock()
	defer t.mu.Unlock()
	var settled []domain.InputSettled
	for _, event := range t.Dispatched {
		if s, ok := event.(domain.InputSettled); ok {
			settled = append(settled, s)
		}
	}
	return settled
}
