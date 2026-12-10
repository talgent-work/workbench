//go:build integration

package agent_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"

	"github.com/talgent-work/workbench/internal/business/agent"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
	"github.com/talgent-work/workbench/internal/testsupport/mysqltest"
)

// A Work and the Outbox records of its events commit together on the real
// database: a use case whose dispatch fails rolls the Work's change back,
// and one that commits leaves the record its handler's Relay runs.
func TestAWorkAndTheRecordsOfItsEventsCommitTogether(t *testing.T) {
	ctx := context.Background()
	db, err := xorm.NewEngine("mysql", mysqltest.Database(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	jdb, err := jimuxorm.New(db)
	require.NoError(t, err)
	ob, err := eventbus.NewOutbox(agent.Context, eventbus.OutboxOption{}, jdb, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.NoError(t, outbox.Bind(ob, "agent.test-stop-requested", func(context.Context, domain.WorkStopRequested) error { return nil }))
	events := &failingEvents{Dispatcher: ob}
	tx := agent.NewTransactions(jdb, events)
	works := agent.NewCommittedWorks(jdb, time.Now)
	seeded := seedWork(t, db, seedDefinition(t, db), workSeed{subject: "rollback", state: domain.WorkWorking}).ID
	records := func() int64 {
		count, err := db.Table(eventbus.OutboxTable(agent.Context)).Count()
		require.NoError(t, err)
		return count
	}
	stop := func(ctx context.Context) error {
		work, err := works.Get(ctx, seeded)
		if err != nil {
			return err
		}
		if err := work.Stop("stop-request", false); err != nil {
			return err
		}
		return command.SaveWork(ctx, tx, works, work)
	}

	events.failing = true
	require.Error(t, tx.Within(ctx, stop))
	stored, err := works.Get(ctx, seeded)
	require.NoError(t, err)
	require.Equal(t, domain.WorkWorking, stored.State, "the stop rolled back with its events")
	require.Zero(t, records())

	events.failing = false
	require.NoError(t, tx.Within(ctx, stop))
	stored, err = works.Get(ctx, seeded)
	require.NoError(t, err)
	require.Equal(t, "stop-request", stored.StopRequestReference)
	require.EqualValues(t, 1, records(), "the stop request is recorded for its handler")
}

// failingEvents fails a dispatch after the Outbox took its events, as an
// Outbox that cannot record them does.
type failingEvents struct {
	domainevent.Dispatcher
	failing bool
}

func (f *failingEvents) DispatchAll(ctx context.Context, events []domainevent.Event) error {
	if err := f.Dispatcher.DispatchAll(ctx, events); err != nil {
		return err
	}
	if f.failing {
		return errors.New("records not written")
	}
	return nil
}
