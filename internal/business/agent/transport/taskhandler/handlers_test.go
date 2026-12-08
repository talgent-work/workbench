package taskhandler_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"

	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// recorded is every recovery use case, recording each call and failing with
// err.
type recorded struct {
	calls []string
	err   error
}

func (r *recorded) call(format string, args ...any) error {
	r.calls = append(r.calls, fmt.Sprintf(format, args...))
	return r.err
}

func (r *recorded) ReconcileExecution(_ context.Context, id string) error {
	return r.call("reconcile %s", id)
}
func (r *recorded) RunLongExecutionStep(_ context.Context, id string) error {
	return r.call("long step %s", id)
}
func (r *recorded) RecoverWork(_ context.Context, id string) error { return r.call("recover %s", id) }
func (r *recorded) SendWorkReclamation(_ context.Context, id string) error {
	return r.call("reclaim %s", id)
}
func (r *recorded) CloseRemovedApplicationWork(_ context.Context, app, work string) error {
	return r.call("close %s of %s", work, app)
}
func (r *recorded) DeliverInputChangeNotice(_ context.Context, work string, change domain.InputChange) error {
	return r.call("notice %s of %s: %s %s at %s", work, change.ID, change.Operation, change.File, change.At.UTC().Format(time.RFC3339))
}
func (r *recorded) Sweep(context.Context) error { return r.call("sweep") }

// Each task runs its one use case once with what its payload names, and
// returns the use case's failure as is, for the lane to retry.
func TestEachRecoveryTaskDelegatesOnce(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	change := domain.InputChange{ID: "change-1", Directory: domain.Directory{Name: "inputs", Owner: []domain.OwnerFact{{Condition: "work", Value: "work-1"}}},
		File: "a.txt", Operation: domain.FileAdded, At: at}
	build := map[string]func() (componenttask.Task, error){
		"reconcile exec-1":      func() (componenttask.Task, error) { return agenttask.NewReconcileExecution("exec-1") },
		"long step exec-1":      func() (componenttask.Task, error) { return agenttask.NewRunLongExecutionStep("exec-1") },
		"recover work-1":        func() (componenttask.Task, error) { return agenttask.NewRecoverWork("work-1") },
		"reclaim work-1":        func() (componenttask.Task, error) { return agenttask.NewRequestWorkReclamation("work-1") },
		"close work-1 of app-1": func() (componenttask.Task, error) { return agenttask.NewCloseRemovedApplicationWork("work-1", "app-1") },
		"notice work-1 of change-1: " + string(domain.FileAdded) + " a.txt at 2026-12-08T10:00:00Z": func() (componenttask.Task, error) { return agenttask.NewDeliverInputChangeNotice("work-1", change) },
		"sweep": agenttask.NewSweepRecovery,
	}
	for want, task := range build {
		t.Run(want, func(t *testing.T) {
			queued, err := task()
			require.NoError(t, err)
			for _, cause := range []error{nil, errors.New("unavailable")} {
				app := &recorded{err: cause}
				recoveryLane, preparationLane := lanes(t, app)
				serving := recoveryLane
				if queued.Queue() == agenttask.PreparationQueue {
					serving = preparationLane
				}
				err := serving.Handle(context.Background(), queued)
				require.ErrorIs(t, err, cause)
				require.NotErrorIs(t, err, componenttask.ErrPermanent)
				require.Equal(t, []string{want}, app.calls)
			}
		})
	}
}
