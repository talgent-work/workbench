package application

import (
	"context"
	"errors"
	"strings"
	"time"

	componenttask "github.com/go-jimu/components/task"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// Recovery queues and performs Agent's tasks: its retained recovery
// obligations, whose wake only enqueues the task for one object while its
// handler performs one step from current state and the periodic sweep
// re-wakes every unfinished object, and the deliveries it queues once, such as
// a Work Reclamation Request or an input change notice.
type Recovery struct {
	app      *Application
	enqueuer componenttask.Enqueuer
	// objects queues and runs the obligations' tasks, coalesced by object.
	objects    ObjectTasks
	executions domain.AgentExecutionRepository
	lookups    query.ExecutionQueryRepository
	// reconciliation fulfils the steps each execution decides.
	reconciliation *command.ReconcileExecutionHandler
	// storage receives each queued Workspace Reclamation Request.
	storage command.StoragePort
	// reconnection retries the Resume a marked Work is owed while its
	// Managed Computer is reachable; nil where no Managed Computer is
	// reached.
	reconnection OwedResumes
	// inbox applies each Integration Message Recovery follows once, its
	// changes committing with the message's Inbox record.
	inbox command.MessageInbox
}

// ObjectTasks queues and runs tasks that each recover one object from its
// current state. A wake collapses only into a task for the object that has
// not started; the attempts for one object run one at a time, and a wake
// meeting a running attempt is handed to it, which calls rerun once it ends,
// so a change committed elsewhere during an attempt is recovered without
// waiting for the periodic sweep. A wake under the running attempt itself,
// from a change it committed, queues nothing.
type ObjectTasks interface {
	Wake(ctx context.Context, object string, task componenttask.Task, opts ...componenttask.EnqueueOption) error
	Run(ctx context.Context, object string, run, rerun func(context.Context) error) error
}

// OwedResumes retries the Resume a Work marked ReachResumeDue is owed once
// its Managed Computer is reachable (Retry on reconnection).
type OwedResumes interface {
	RetryOwedResume(ctx context.Context, workID string) error
}

func NewRecovery(app *Application, enqueuer componenttask.Enqueuer, objects ObjectTasks, executions domain.AgentExecutionRepository, lookups query.ExecutionQueryRepository, reconciliation *command.ReconcileExecutionHandler, storage command.StoragePort, reconnection OwedResumes, inbox command.MessageInbox) *Recovery {
	return &Recovery{app: app, enqueuer: enqueuer, objects: objects, executions: executions, lookups: lookups, reconciliation: reconciliation, storage: storage, reconnection: reconnection, inbox: inbox}
}

// RequestWorkReclamation queues the Work Reclamation Request of a Cloud Work
// that reached Closed (Request Work reclamation); a Work on a Managed
// Computer mounted no Work Directories. The task is keyed by the Work, so a
// repeated request collapses into the task already queued; it is retried, up
// to its ceiling, until Storage accepts the request, and a request that
// exhausts them ends as a reclamation failure its lane logs.
func (r *Recovery) RequestWorkReclamation(ctx context.Context, closed domain.WorkClosedEvent) error {
	if !closed.Cloud {
		return nil
	}
	task, err := agenttask.NewRequestWorkReclamation(closed.WorkID)
	if err != nil {
		return err
	}
	return r.enqueuer.Enqueue(ctx, task, agenttask.Reclamation()...)
}

// SendWorkReclamation delivers a queued Work Reclamation Request through
// Storage's contract, naming only the Work.
func (r *Recovery) SendWorkReclamation(ctx context.Context, workID string) error {
	return r.storage.RequestWorkReclamation(ctx, workID)
}

const preparationAttemptTimeout = domain.StartupDeadline + time.Minute

// WakeExecution wakes the execution's reconciliation, as after a commit, the
// environment authority's report of a change to one of its sandboxes, or a
// change fact that marked it.
func (r *Recovery) WakeExecution(ctx context.Context, executionID string) error {
	return r.wake(ctx, agenttask.ExecutionObject(executionID), agenttask.RecoveryAttemptTimeout)(agenttask.NewReconcileExecution(executionID))
}

// wakeLongStep wakes the execution's long step, whose attempt may last until
// the Startup Deadline.
func (r *Recovery) wakeLongStep(ctx context.Context, executionID string) error {
	return r.wake(ctx, agenttask.LongStepObject(executionID), preparationAttemptTimeout)(agenttask.NewRunLongExecutionStep(executionID))
}

// WakeWork wakes the Work's own obligations and those of its current
// execution, whose execution requests follow the Work's lifecycle.
func (r *Recovery) WakeWork(ctx context.Context, workID string) error {
	err := r.wakeWorkOnly(ctx, workID)
	execution, lookupErr := r.executions.Latest(ctx, workID)
	if errors.Is(lookupErr, domain.ErrExecutionNotFound) || (lookupErr == nil && execution.State == domain.ExecutionReleased) {
		return err
	}
	if lookupErr != nil {
		return errors.Join(err, lookupErr)
	}
	return errors.Join(err, r.WakeExecution(ctx, execution.ID))
}

// ReconnectWork wakes the reconciliation of the Work's unretired execution
// after Dispatcher reported that its connection ended without a process
// exit, which reconnects its launched process; the report changes no Work
// state.
func (r *Recovery) ReconnectWork(ctx context.Context, workID string) error {
	if strings.TrimSpace(workID) == "" {
		return domain.ErrInvalidWork
	}
	execution, err := r.executions.Latest(ctx, workID)
	if errors.Is(err, domain.ErrExecutionNotFound) {
		return nil
	}
	if err != nil || execution.Retired() {
		return err
	}
	return r.WakeExecution(ctx, execution.ID)
}

// WakeSweep wakes every unfinished obligation now, as on process start, instead
// of waiting for the next periodic sweep.
func (r *Recovery) WakeSweep(ctx context.Context, interval time.Duration) error {
	task, err := agenttask.NewSweepRecovery()
	if err != nil {
		return err
	}
	return r.enqueuer.Enqueue(ctx, task, SweepPolicy(interval)...)
}

// SweepPolicy runs a sweep once, never retries it, and lets one sweep start
// per interval however many replicas fire it. A failed sweep is replaced by the
// next one.
func SweepPolicy(interval time.Duration) []componenttask.EnqueueOption {
	return []componenttask.EnqueueOption{componenttask.WithMaxRetry(0), componenttask.WithTimeout(interval), componenttask.WithUnique(max(interval*9/10, time.Second))}
}

func (r *Recovery) wake(ctx context.Context, object string, timeout time.Duration) func(componenttask.Task, error) error {
	return func(task componenttask.Task, err error) error {
		if err != nil {
			return err
		}
		// One wake retries a bounded number of times; the obligation stays
		// on its object, and the periodic sweep wakes it again.
		options := agenttask.Recovery(timeout)
		if err := componenttask.NewEnqueueOptions(options...).Validate(); err != nil {
			return err
		}
		return r.objects.Wake(ctx, object, task, options...)
	}
}

// ReconcileExecution takes the short steps the execution decides and wakes
// its long step when one is due, even when a short step failed.
func (r *Recovery) ReconcileExecution(ctx context.Context, executionID string) error {
	return r.objects.Run(ctx, agenttask.ExecutionObject(executionID), func(ctx context.Context) error {
		long, err := r.reconciliation.Reconcile(ctx, executionID)
		if long {
			err = errors.Join(err, r.wakeLongStep(ctx, executionID))
		}
		return err
	}, func(ctx context.Context) error { return r.WakeExecution(ctx, executionID) })
}

// RunLongExecutionStep takes the long step the execution decides now.
func (r *Recovery) RunLongExecutionStep(ctx context.Context, executionID string) error {
	return r.objects.Run(ctx, agenttask.LongStepObject(executionID), func(ctx context.Context) error {
		return r.reconciliation.RunLongStep(ctx, executionID)
	}, func(ctx context.Context) error { return r.wakeLongStep(ctx, executionID) })
}

// CredentialChangedConsumer names the Inbox records of Credential Changed.
const CredentialChangedConsumer = "agent.credential-changed"

// credentialAttempts bounds the Inbox transactions one delivery of
// Credential Changed tries when an execution changed concurrently.
const credentialAttempts = 3

// CredentialChanged follows Marketplace's fact that an authorization's
// credential changed: every delivered execution using it receives the
// current credentials, so Works sharing the authorization change together;
// each marked execution's reconciliation delivers them. The marks commit
// with the message's Inbox record, whose message ID it is given, so an
// execution changed concurrently rolls them back together, to be marked
// again on fresh state. Agent never polls authorizations. Repeated or
// reordered facts lead to the same delivery of whatever Marketplace
// supplies now.
func (r *Recovery) CredentialChanged(ctx context.Context, messageID, authorizationID string) error {
	if strings.TrimSpace(authorizationID) == "" {
		return domain.ErrInvalidWork
	}
	var marked []string
	err := command.ApplyMessage(ctx, r.inbox, CredentialChangedConsumer, messageID, credentialAttempts, func(ctx context.Context) error {
		ids, err := r.lookups.ListExecutionsUsingAuthorization(ctx, authorizationID)
		if err != nil {
			return err
		}
		marked, err = r.reconciliation.MarkCredentialsChanged(ctx, ids)
		return err
	})
	if err != nil {
		return err
	}
	failures := make([]error, 0, len(marked))
	for _, id := range marked {
		failures = append(failures, r.WakeExecution(ctx, id))
	}
	return errors.Join(failures...)
}

// RecoverWork applies what the Work's execution reported and passes the
// Work's execution requests to it first, so a retained request that keeps failing never
// holds back the report that would settle it, then advances the Work's
// retained control requests and waiting timeout. Each step runs regardless of the others'
// outcome, and every failure is returned together. Accepted input needs no retry here:
// Dispatcher's input buffer delivers it.
func (r *Recovery) RecoverWork(ctx context.Context, workID string) error {
	return r.objects.Run(ctx, agenttask.WorkObject(workID), func(ctx context.Context) error {
		return r.recoverWork(ctx, workID)
	}, func(ctx context.Context) error { return r.wakeWorkOnly(ctx, workID) })
}

func (r *Recovery) recoverWork(ctx context.Context, workID string) error {
	commands := r.app.Commands
	// The Work's execution requests and its execution's reports are passed again, so a
	// lost Domain Event is repaired, and native feedback lost on the way is
	// made up by Dispatcher's current observation of the process.
	coordinated := commands.ExecutionCoordination.Coordinate(ctx, workID)
	observed := commands.ApplyExecutionFeedback.Handle(ctx, command.ExecutionFeedback{WorkID: workID, Kind: command.ProcessObserved})
	retained := commands.RecoverWork.Handle(ctx, workID)
	// A close request the Work kept while it stopped applies once stopped; the
	// event that applies it may have been lost.
	kept := commands.CloseWork.ApplyKeptClose(ctx, workID)
	// A Resume owed on its Computer's reconnection is retried here too, so a
	// lost Computer Became Reachable or a failed retry does not wait for the
	// machine's next return.
	var owed error
	if r.reconnection != nil {
		owed = r.reconnection.RetryOwedResume(ctx, workID)
	}
	return errors.Join(coordinated, observed, retained, kept, owed)
}

const sweepPage = 100

// Sweep wakes every unfinished recovery obligation: the reconciliation of
// each unreleased execution, Works holding execution or closure obligations,
// and open Desks no start claims. Completed history is never listed.
func (r *Recovery) Sweep(ctx context.Context) error {
	queries := r.app.Queries
	return errors.Join(
		sweep(ctx, r.lookups.ListOutstandingExecutions, r.WakeExecution, identity),
		sweep(ctx, pageOf(queries.ListRecoveryWorks.Handle), r.wakeWorkOnly, identity),
		r.app.Commands.ReconcileDesks.Handle(ctx),
	)
}

// wakeWorkOnly wakes the Work's own obligations, not its execution's, which
// the sweep wakes on their own.
func (r *Recovery) wakeWorkOnly(ctx context.Context, workID string) error {
	return r.wake(ctx, agenttask.WorkObject(workID), agenttask.RecoveryAttemptTimeout)(agenttask.NewRecoverWork(workID))
}

func pageOf(list func(context.Context, string) ([]string, error)) func(context.Context, string, int) ([]string, error) {
	return func(ctx context.Context, after string, _ int) ([]string, error) { return list(ctx, after) }
}

func identity(id string) string { return id }

// sweep wakes each listed object; one failed wake does not stop the others.
// Paging ends on an empty page, so it does not depend on a list's page size.
func sweep[T any](ctx context.Context, list func(context.Context, string, int) ([]T, error), wake func(context.Context, T) error, key func(T) string) error {
	var failures []error
	after := ""
	for {
		ids, err := list(ctx, after, sweepPage)
		// A page judged in part still wakes what it could judge.
		failures = append(failures, err)
		if len(ids) == 0 {
			return errors.Join(failures...)
		}
		for _, id := range ids {
			if err := wake(ctx, id); err != nil {
				failures = append(failures, err)
			}
			after = key(id)
		}
	}
}
