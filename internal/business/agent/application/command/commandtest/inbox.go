package commandtest

import (
	"context"
	"sync"
)

// Inbox stands in for Agent's message Inbox: it runs a message's effect once
// per consumer and message ID, recording the pair only when the effect
// succeeds, as a rolled-back transaction would. With Tx set, each effect
// runs in a transaction of it, as the real Inbox's does.
type Inbox struct {
	mu      sync.Mutex
	applied map[[2]string]bool
	// Runs counts the effects run, duplicates excluded.
	Runs int
	Tx   *Transactions
}

func (i *Inbox) Within(ctx context.Context, consumer, messageID string, fn func(context.Context) error) (bool, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	key := [2]string{consumer, messageID}
	if i.applied[key] {
		return true, nil
	}
	i.Runs++
	run := fn
	if i.Tx != nil {
		run = func(ctx context.Context) error { return i.Tx.Within(ctx, fn) }
	}
	if err := run(ctx); err != nil {
		return false, err
	}
	if i.applied == nil {
		i.applied = map[[2]string]bool{}
	}
	i.applied[key] = true
	return false, nil
}
