// Package publicationtest runs a context's publications on an in-memory
// Outbox, so a unit test commits real Domain Events as a use case does and
// reads the Integration Messages the Relay publishes from them.
package publicationtest

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/event/outbox/outboxtest"
	"github.com/go-jimu/components/message"
	"github.com/go-jimu/components/message/inbox"
	"github.com/go-jimu/components/message/inbox/inboxtest"
	"github.com/go-jimu/components/transaction"
	"github.com/go-jimu/components/transaction/transactiontest"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/testsupport/relaytest"
)

// Relay is a context's Outbox, with its publications bound, on an in-memory
// store, and the messages its Relay published.
type Relay struct {
	Outbox    *outbox.Outbox
	Store     *outboxtest.Store
	Manager   *transaction.Manager
	Published *relaytest.Published
}

// Start binds a context's publications with bind and runs the Relay until
// the test ends.
func Start(t testing.TB, bind func(*outbox.Outbox, message.Publisher) error) *Relay {
	t.Helper()
	manager, err := transaction.NewManager(&transactiontest.Driver{})
	require.NoError(t, err)
	store := &outboxtest.Store{Manager: manager}
	ob, err := outbox.New(store, outbox.NewRegistry(), outbox.WithPollInterval(10*time.Millisecond), outbox.WithLogger(slog.New(slog.DiscardHandler)))
	require.NoError(t, err)
	published := &relaytest.Published{}
	require.NoError(t, bind(ob, published))
	done := make(chan error, 1)
	go func() { done <- ob.Run(context.Background()) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, ob.Shutdown(ctx))
		require.NoError(t, <-done)
	})
	return &Relay{Outbox: ob, Store: store, Manager: manager, Published: published}
}

// Commit dispatches events in one committed transaction, as a use case does.
func (r *Relay) Commit(t testing.TB, events ...event.Event) {
	t.Helper()
	require.NoError(t, r.Manager.Within(context.Background(), func(ctx context.Context) error {
		return r.Outbox.DispatchAll(ctx, events)
	}))
}

// Handlers returns the names of the must-run handlers the committed events
// left records for, sorted.
func (r *Relay) Handlers() []string {
	var names []string
	for _, record := range r.Store.Records() {
		names = append(names, record.Handler)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Publish commits event and returns the one message the Relay published
// from it under the binding named binding.
func (r *Relay) Publish(t testing.TB, binding string, e event.Event) message.Message {
	t.Helper()
	before := len(r.Published.Messages())
	r.Commit(t, e)
	messages := r.Published.Await(t, before+1)
	require.Len(t, messages, before+1, "one event publishes one message")
	require.Contains(t, r.Handlers(), binding)
	return messages[before]
}

// Committing is a dispatcher that commits each DispatchAll in a transaction
// of its own, for a fake repository that dispatches as a saved Root does.
func (r *Relay) Committing() event.Dispatcher { return committing{r} }

type committing struct{ relay *Relay }

func (c committing) Dispatch(ctx context.Context, e event.Event) error {
	return c.DispatchAll(ctx, []event.Event{e})
}

func (c committing) DispatchAll(ctx context.Context, events []event.Event) error {
	return c.relay.Manager.Within(ctx, func(ctx context.Context) error {
		return c.relay.Outbox.DispatchAll(ctx, events)
	})
}

// PublishTwice commits event e twice, each dispatch in a transaction of its
// own as a sweep that re-asserts a fact does, and checks the two messages
// the Relay published under the binding named binding carry the same ID, so
// a consumer's Inbox applies the fact once.
func (r *Relay) PublishTwice(t testing.TB, binding string, e event.Event) {
	t.Helper()
	first := r.Publish(t, binding, e)
	second := r.Publish(t, binding, e)
	require.Equal(t, first.ID(), second.ID(), "the same fact is the same message")

	manager, err := transaction.NewManager(&transactiontest.Driver{})
	require.NoError(t, err)
	ib, err := inbox.New(&inboxtest.Store{Manager: manager}, manager)
	require.NoError(t, err)
	applied := 0
	for _, msg := range []message.Message{first, second} {
		_, err := ib.Within(context.Background(), "consumer", msg.ID(), func(context.Context) error {
			applied++
			return nil
		})
		require.NoError(t, err)
	}
	require.Equal(t, 1, applied, "the Inbox applies the fact once")
}
