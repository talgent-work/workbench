// Package relaytest runs a bounded context's Outbox on its real database in
// a test, with its publications bound to a recording publisher, so a test
// observes what the context publishes only once its change committed.
package relaytest

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/message"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
)

// Start builds the Outbox of the context named name on db as the process
// does, binds its publications with bind to a Published, and runs its Relay
// until the test ends.
func Start(t testing.TB, db *jimuxorm.DB, name string, bind func(*outbox.Outbox, message.Publisher) error) (*outbox.Outbox, *Published) {
	t.Helper()
	ob, err := eventbus.NewOutbox(name, eventbus.OutboxOption{
		PollInterval: database.Duration(20 * time.Millisecond),
		MinBackoff:   database.Duration(20 * time.Millisecond),
		MaxBackoff:   database.Duration(100 * time.Millisecond),
	}, db, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	published := &Published{}
	require.NoError(t, bind(ob, published))
	done := make(chan error, 1)
	go func() { done <- ob.Run(context.Background()) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, ob.Shutdown(ctx))
		require.NoError(t, <-done)
	})
	return ob, published
}

// Published records every message the Relay published, in order; Fail makes
// the next publications fail, as an unreachable broker does.
type Published struct {
	mu       sync.Mutex
	messages []message.Message
	failing  bool
}

// Publish implements message.Publisher.
func (p *Published) Publish(_ context.Context, msg message.Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failing {
		return errUnreachable
	}
	p.messages = append(p.messages, msg)
	return nil
}

// Fail makes publications fail until it is called with false.
func (p *Published) Fail(failing bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failing = failing
}

// Messages returns the messages published so far.
func (p *Published) Messages() []message.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]message.Message(nil), p.messages...)
}

// Await waits until at least n messages were published and returns them.
func (p *Published) Await(t testing.TB, n int) []message.Message {
	t.Helper()
	require.Eventually(t, func() bool { return len(p.Messages()) >= n }, 5*time.Second, 10*time.Millisecond, "the Relay publishes %d messages", n)
	return p.Messages()
}

// Never asserts that nothing is published for a while, as after a change
// that rolled back.
func (p *Published) Never(t testing.TB) {
	t.Helper()
	require.Never(t, func() bool { return len(p.Messages()) > 0 }, 300*time.Millisecond, 20*time.Millisecond, "nothing is published")
}

type unreachable struct{}

func (unreachable) Error() string { return "relaytest: broker unreachable" }

var errUnreachable error = unreachable{}
