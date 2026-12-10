// Package task defines Agent's internal recovery task contracts.
//
// Every task concerns the one object it recovers. An obligation's tasks
// (Reconcile execution, its long step, Recover Work) are coalesced by that
// object: a wake collapses only into a task for it that has not started, and
// a wake meeting a running attempt runs again after it, so a change committed
// while an attempt runs is never left to the periodic sweep. Deliveries are
// keyed by their object, so a task already waiting, retrying or running for it
// absorbs a repeated one.
package task

import (
	"strings"
	"time"

	componenttask "github.com/go-jimu/components/task"
	agenttaskv1 "github.com/talgent-work/workbench/gen/agent/task/v1"
	"google.golang.org/protobuf/proto"
)

const (
	// RecoveryQueue carries short recovery steps for executions and Works.
	RecoveryQueue = "agent-recovery"
	// PreparationQueue carries work that may hold a worker for minutes: an
	// execution's long step.
	PreparationQueue = "agent-preparation"
)

// RecoveryAttemptTimeout bounds one attempt of a task on the recovery queue.
const RecoveryAttemptTimeout = 2 * time.Minute

// RecoveryRetries bounds the retries of one wake of a recovery task. A wake
// that exhausts them is archived with its last error, which the worker logs
// as an error; the obligation itself stays on its object, so the periodic
// sweep wakes it again once per interval, and the next wake replaces the
// archived task. An execution's long step ends no later than its Startup
// Deadline, which fails the start naming its last setback.
const RecoveryRetries = 10

// Recovery is the policy of a recovery task: at most RecoveryRetries retries,
// each attempt bounded by timeout.
func Recovery(timeout time.Duration) []componenttask.EnqueueOption {
	return []componenttask.EnqueueOption{componenttask.WithMaxRetry(RecoveryRetries), componenttask.WithTimeout(timeout)}
}

// ReclamationRetries bounds the delivery of a Work Reclamation Request: with
// the recovery queue's delays, Storage may be away for about twenty minutes.
// Agent keeps no reclamation obligation, so a request that exhausts them is
// a terminal reclamation failure, which the lane logs as an error whose task
// ID names the Work.
const ReclamationRetries = 25

// Reclamation is the policy of a Work Reclamation Request task.
func Reclamation() []componenttask.EnqueueOption {
	return []componenttask.EnqueueOption{componenttask.WithMaxRetry(ReclamationRetries), componenttask.WithTimeout(RecoveryAttemptTimeout)}
}

// RemovedApplicationCloseRetries bounds the close of one Work of a removed
// Application. Agent keeps no obligation for it, so a close that exhausts
// them is logged by the lane as an error whose task ID names the Work, which
// then stops at its idle timeout.
const RemovedApplicationCloseRetries = 10

// RemovedApplicationClose is the policy of a removed Application's Work close.
func RemovedApplicationClose() []componenttask.EnqueueOption {
	return []componenttask.EnqueueOption{componenttask.WithMaxRetry(RemovedApplicationCloseRetries), componenttask.WithTimeout(RecoveryAttemptTimeout)}
}

// InputChangeNoticeRetries bounds the delivery of one input change notice.
// Agent keeps no obligation for it, so a delivery that exhausts them is
// logged by the lane as an error whose task ID names the Work, and nothing
// wakes it again.
const InputChangeNoticeRetries = 10

// InputChangeNotice is the policy of an input change notice delivery.
func InputChangeNotice() []componenttask.EnqueueOption {
	return []componenttask.EnqueueOption{componenttask.WithMaxRetry(InputChangeNoticeRetries), componenttask.WithTimeout(RecoveryAttemptTimeout)}
}

var (
	ReconcileExecution   = componenttask.Definition{Kind: "agent.execution.reconcile.v1", Queue: RecoveryQueue}
	RunLongExecutionStep = componenttask.Definition{Kind: "agent.execution.run-long-step.v1", Queue: PreparationQueue}
	RecoverWork          = componenttask.Definition{Kind: "agent.work.recover.v1", Queue: RecoveryQueue}
	SweepRecovery        = componenttask.Definition{Kind: "agent.recovery.sweep.v1", Queue: RecoveryQueue}
	// RequestWorkReclamation delivers a Closed Work's one request to
	// Storage; it is a delivery, not a recovery obligation of the Work. Its
	// wire name, its payload message (RequestWorkspaceReclamationTaskV1) and
	// its task key keep their earlier "workspace" spelling: tasks already
	// queued under them must still be decoded and deduplicated.
	RequestWorkReclamation = componenttask.Definition{Kind: "agent.workspace.request-reclamation.v1", Queue: RecoveryQueue}
	// CloseRemovedApplicationWork closes one Work of a removed Application.
	CloseRemovedApplicationWork = componenttask.Definition{Kind: "agent.work.close-removed-application.v1", Queue: RecoveryQueue}
	// DeliverInputChangeNotice delivers one Work the notice of one change in
	// its located inputs.
	DeliverInputChangeNotice = componenttask.Definition{Kind: "agent.work.deliver-input-change-notice.v1", Queue: RecoveryQueue}
)

// NewReconcileExecution wakes the execution's short steps; ExecutionObject
// coalesces it.
func NewReconcileExecution(executionID string) (componenttask.Task, error) {
	return coalesced(ReconcileExecution, executionID, &agenttaskv1.ReconcileExecutionTaskV1{ExecutionId: executionID})
}

// NewRunLongExecutionStep wakes the execution's long step on the preparation
// queue, whose workers short steps never wait for; LongStepObject coalesces
// it.
func NewRunLongExecutionStep(executionID string) (componenttask.Task, error) {
	return coalesced(RunLongExecutionStep, executionID, &agenttaskv1.RunLongExecutionStepTaskV1{ExecutionId: executionID})
}

// NewRecoverWork wakes the Work's own obligations; WorkObject coalesces it.
func NewRecoverWork(workID string) (componenttask.Task, error) {
	return coalesced(RecoverWork, workID, &agenttaskv1.RecoverWorkTaskV1{WorkId: workID})
}

// ExecutionObject, LongStepObject and WorkObject name the objects whose
// tasks are coalesced: an execution's short steps, its long step, which runs
// beside them, and a Work's own obligations.
func ExecutionObject(executionID string) string { return "agent:execution:" + executionID }
func LongStepObject(executionID string) string  { return "agent:execution-long-step:" + executionID }
func WorkObject(workID string) string           { return "agent:work:" + workID }

// NewRequestWorkReclamation queues a Closed Work's Work Reclamation Request,
// keyed by the Work. A request naming no Work is refused: Storage would have
// nothing to reclaim.
func NewRequestWorkReclamation(workID string) (componenttask.Task, error) {
	if strings.TrimSpace(workID) == "" {
		return componenttask.Task{}, componenttask.ErrNilPayload
	}
	return keyed(RequestWorkReclamation, "workspace-reclamation", workID, &agenttaskv1.RequestWorkspaceReclamationTaskV1{WorkId: workID})
}

// NewCloseRemovedApplicationWork queues the close of one Work of a removed
// Application, keyed by the Work, so a repeated fact collapses into the task
// already queued.
func NewCloseRemovedApplicationWork(workID, applicationID string) (componenttask.Task, error) {
	if strings.TrimSpace(applicationID) == "" {
		return componenttask.Task{}, componenttask.ErrNilPayload
	}
	return keyed(CloseRemovedApplicationWork, "removed-application-work", workID,
		&agenttaskv1.CloseRemovedApplicationWorkTaskV1{WorkId: workID, ApplicationId: applicationID})
}

// NewSweepRecovery is the static envelope fired by the periodic sweep. It has
// no fixed key: a failed sweep is archived, and an archived task would hold a
// fixed key and suppress every later sweep. Overlap is bounded by uniqueness
// for one interval instead.
func NewSweepRecovery() (componenttask.Task, error) {
	return componenttask.NewProto(SweepRecovery, &agenttaskv1.SweepRecoveryTaskV1{})
}

// coalesced builds a task without a provider identity; its object coalesces
// its wakes.
func coalesced(def componenttask.Definition, id string, payload proto.Message) (componenttask.Task, error) {
	if strings.TrimSpace(id) == "" {
		return componenttask.Task{}, componenttask.ErrNilPayload
	}
	return componenttask.NewProto(def, payload)
}

// keyed builds a task whose provider identity is its kind and object, so
// duplicate deliveries for one object collapse into one task.
func keyed(def componenttask.Definition, object, id string, payload proto.Message) (componenttask.Task, error) {
	if strings.TrimSpace(id) == "" {
		return componenttask.Task{}, componenttask.ErrNilPayload
	}
	return componenttask.NewProto(def, payload, componenttask.WithID("agent:"+object+":"+id))
}
