//go:build integration

package agent

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/sealing/sealingtest"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"

	domainevent "github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/testsupport/mysqltest"
)

type unavailableViews struct{ query.WorkQueryRepository }

func (unavailableViews) GetWorkView(context.Context, string) (query.WorkView, error) {
	return query.WorkView{}, errors.New("view unavailable")
}

// A committed execution change wakes the execution's reconciliation and
// dispatches the events it recorded, once; a change that loses to a
// concurrent one does neither.
func TestCommittedExecutionWakesAndDispatchesOnlyAfterItsCommit(t *testing.T) {
	ctx := context.Background()
	db, err := xorm.NewEngine("mysql", mysqltest.Database(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	jdb, err := jimuxorm.New(db)
	require.NoError(t, err)
	events := &recordedEvents{}
	tx := newTransactions(jdb, events)
	var woken []string
	executions := newCommittedExecutions(jdb, sealingtest.Sealer(), time.Now, &workStateUpdates{reader: unavailableViews{}, logger: slog.New(slog.DiscardHandler)})
	executions.wake = func(_ context.Context, id string) { woken = append(woken, id) }

	launch := domain.LaunchSpecification{WorkModel: domain.WorkModelSelection{ConfigurationID: "default"}, WorkID: "committed-work", HarnessSessionReference: "context",
		ContextMode: domain.ContextContinue, RepresentedPerson: "owner", AgentHarness: "claude-code"}
	run, err := domain.BeginExecution(domain.ExecutionBeginning{Admitted: domain.WorkStartAdmitted{WorkID: launch.WorkID, StartAdmittedAt: time.UnixMilli(time.Now().UnixMilli()), DeskID: "desk"}, Launch: launch, Realization: domain.RealizationCloud})
	require.NoError(t, err)
	require.ErrorIs(t, executions.Save(ctx, run), errSavedOutsideTransaction, "an execution is saved only in a use case's transaction")
	require.NoError(t, command.CommitExecution(ctx, tx, executions, run))
	require.Equal(t, []string{run.ID}, woken, "a committed execution's reconciliation is woken")
	events.dispatched = nil

	current, err := executions.Get(ctx, run.ID)
	require.NoError(t, err)
	stale, err := executions.Get(ctx, run.ID)
	require.NoError(t, err)
	commandtest.Submit(current)
	_, err = current.RecordCreationAnswer(domain.CreationAnswer{EnvironmentID: current.ID})
	require.NoError(t, err)
	_, err = current.RecordLaunch(domain.HarnessLaunch{ProcessID: "process"})
	require.NoError(t, err)
	changed, err := current.ConfirmReady(domain.ReadinessReport{Prepared: true, Started: true}, time.Now())
	require.NoError(t, err)
	require.True(t, changed)
	require.NoError(t, command.CommitExecution(ctx, tx, executions, current))
	require.Len(t, events.dispatched, 1)
	require.Equal(t, domain.EventKindExecutionReady, events.dispatched[0].Kind())
	require.Equal(t, []string{run.ID, run.ID}, woken)

	require.Zero(t, current.Events.Len(), "dispatched events are drained")

	commandtest.Submit(stale)
	_, err = stale.RecordCreationAnswer(domain.CreationAnswer{EnvironmentID: "other"})
	require.NoError(t, err)
	require.ErrorIs(t, command.CommitExecution(ctx, tx, executions, stale), domain.ErrConcurrentModification)
	require.Len(t, events.dispatched, 1, "a lost change dispatches nothing")
	require.Len(t, woken, 2, "a lost change wakes nothing")
}

// An execution and the Outbox records of its events commit together on the
// real database: a dispatch that fails rolls the change back with them, and a
// save that commits leaves one record its handler's Relay runs.
func TestAnExecutionAndTheRecordsOfItsEventsCommitTogether(t *testing.T) {
	ctx := context.Background()
	db, err := xorm.NewEngine("mysql", mysqltest.Database(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	jdb, err := jimuxorm.New(db)
	require.NoError(t, err)
	ob, err := eventbus.NewOutbox(Context, eventbus.OutboxOption{}, jdb, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.NoError(t, outbox.Bind(ob, "agent.test-ready", func(context.Context, domain.ExecutionReady) error { return nil }))
	events := &interruptible{Dispatcher: ob}
	tx := newTransactions(jdb, events)
	executions := newCommittedExecutions(jdb, sealingtest.Sealer(), time.Now, &workStateUpdates{reader: unavailableViews{}, logger: slog.New(slog.DiscardHandler)})
	records := func() int64 {
		count, err := db.Table(eventbus.OutboxTable(Context)).Count()
		require.NoError(t, err)
		return count
	}

	launch := domain.LaunchSpecification{WorkModel: domain.WorkModelSelection{ConfigurationID: "default"}, WorkID: "recorded-work", HarnessSessionReference: "context",
		ContextMode: domain.ContextContinue, RepresentedPerson: "owner", AgentHarness: "claude-code"}
	run, err := domain.BeginExecution(domain.ExecutionBeginning{Admitted: domain.WorkStartAdmitted{WorkID: launch.WorkID, StartAdmittedAt: time.UnixMilli(time.Now().UnixMilli()), DeskID: "desk"}, Launch: launch, Realization: domain.RealizationCloud})
	require.NoError(t, err)
	require.NoError(t, command.CommitExecution(ctx, tx, executions, run))
	ready := func() *domain.AgentExecution {
		current, err := executions.Get(ctx, run.ID)
		require.NoError(t, err)
		commandtest.Submit(current)
		_, err = current.RecordCreationAnswer(domain.CreationAnswer{EnvironmentID: current.ID})
		require.NoError(t, err)
		_, err = current.RecordLaunch(domain.HarnessLaunch{ProcessID: "process"})
		require.NoError(t, err)
		changed, err := current.ConfirmReady(domain.ReadinessReport{Prepared: true, Started: true}, time.Now())
		require.NoError(t, err)
		require.True(t, changed)
		return current
	}

	events.failing = true
	require.Error(t, command.CommitExecution(ctx, tx, executions, ready()))
	stored, err := executions.Get(ctx, run.ID)
	require.NoError(t, err)
	require.False(t, stored.Ready(), "the change rolled back with its events")
	require.Zero(t, records())

	events.failing = false
	require.NoError(t, command.CommitExecution(ctx, tx, executions, ready()))
	require.EqualValues(t, 1, records(), "the ready report is recorded for its handler")
}

// interruptible fails a dispatch after the Outbox took its events, as an
// Outbox that cannot record them does.
type interruptible struct {
	domainevent.Dispatcher
	failing bool
}

func (i *interruptible) DispatchAll(ctx context.Context, events []domainevent.Event) error {
	if err := i.Dispatcher.DispatchAll(ctx, events); err != nil {
		return err
	}
	if i.failing {
		return errors.New("records not written")
	}
	return nil
}

type recordedEvents struct{ dispatched []domainevent.Event }

func (r *recordedEvents) Dispatch(ctx context.Context, e domainevent.Event) error {
	return r.DispatchAll(ctx, []domainevent.Event{e})
}

func (r *recordedEvents) DispatchAll(_ context.Context, events []domainevent.Event) error {
	r.dispatched = append(r.dispatched, events...)
	return nil
}
