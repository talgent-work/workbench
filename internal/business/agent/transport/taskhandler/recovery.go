// Package taskhandler runs Agent's recovery tasks, each by one Application
// recovery use case. A payload that does not decode can never run: it ends
// at once and is archived, and the next wake of its object replaces it.
package taskhandler

import (
	"context"
	"errors"

	componenttask "github.com/go-jimu/components/task"

	agenttaskv1 "github.com/talgent-work/workbench/gen/agent/task/v1"
	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// ExecutionReconciliation is the use case ReconcileExecutionHandler
// delegates to.
type ExecutionReconciliation interface {
	ReconcileExecution(ctx context.Context, executionID string) error
}

// ReconcileExecutionHandler takes an execution's next short step.
type ReconcileExecutionHandler struct{ recovery ExecutionReconciliation }

func (h ReconcileExecutionHandler) Handle(ctx context.Context, _ componenttask.Task, payload *agenttaskv1.ReconcileExecutionTaskV1) error {
	return h.recovery.ReconcileExecution(ctx, payload.GetExecutionId())
}

// LongExecutionStep is the use case RunLongExecutionStepHandler delegates to.
type LongExecutionStep interface {
	RunLongExecutionStep(ctx context.Context, executionID string) error
}

// RunLongExecutionStepHandler takes an execution's long step.
type RunLongExecutionStepHandler struct{ recovery LongExecutionStep }

func (h RunLongExecutionStepHandler) Handle(ctx context.Context, _ componenttask.Task, payload *agenttaskv1.RunLongExecutionStepTaskV1) error {
	return h.recovery.RunLongExecutionStep(ctx, payload.GetExecutionId())
}

// WorkRecovery is the use case RecoverWorkHandler delegates to.
type WorkRecovery interface {
	RecoverWork(ctx context.Context, workID string) error
}

// RecoverWorkHandler performs a Work's own obligations.
type RecoverWorkHandler struct{ recovery WorkRecovery }

func (h RecoverWorkHandler) Handle(ctx context.Context, _ componenttask.Task, payload *agenttaskv1.RecoverWorkTaskV1) error {
	return h.recovery.RecoverWork(ctx, payload.GetWorkId())
}

// WorkReclamation is the use case RequestWorkReclamationHandler delegates to.
type WorkReclamation interface {
	SendWorkReclamation(ctx context.Context, workID string) error
}

// RequestWorkReclamationHandler delivers a Closed Work's Work Reclamation
// Request to Storage. Agent keeps no reclamation obligation: the request
// that exhausts its retries ends there, and the lane's error log, whose task
// ID names the Work, is what shows it.
type RequestWorkReclamationHandler struct{ recovery WorkReclamation }

func (h RequestWorkReclamationHandler) Handle(ctx context.Context, _ componenttask.Task, payload *agenttaskv1.RequestWorkspaceReclamationTaskV1) error {
	return h.recovery.SendWorkReclamation(ctx, payload.GetWorkId())
}

// RemovedApplicationClose is the use case CloseRemovedApplicationWorkHandler
// delegates to.
type RemovedApplicationClose interface {
	CloseRemovedApplicationWork(ctx context.Context, applicationID, workID string) error
}

// CloseRemovedApplicationWorkHandler closes one Work of a removed
// Application. Agent keeps no obligation for the close: one that exhausts its
// retries ends there, the Work stops at its idle timeout, and the lane's
// error log, whose task ID names the Work, is what shows it.
type CloseRemovedApplicationWorkHandler struct{ recovery RemovedApplicationClose }

func (h CloseRemovedApplicationWorkHandler) Handle(ctx context.Context, _ componenttask.Task, payload *agenttaskv1.CloseRemovedApplicationWorkTaskV1) error {
	return h.recovery.CloseRemovedApplicationWork(ctx, payload.GetApplicationId(), payload.GetWorkId())
}

// InputChangeNotices is the use case DeliverInputChangeNoticeHandler
// delegates to.
type InputChangeNotices interface {
	DeliverInputChangeNotice(ctx context.Context, workID string, change domain.InputChange) error
}

// DeliverInputChangeNoticeHandler delivers one Work the notice of one change
// in its located inputs. Agent keeps no obligation for the notice: one that
// exhausts its retries ends there, and the lane's error log, whose task ID
// names the Work and the change, is what shows it.
type DeliverInputChangeNoticeHandler struct{ recovery InputChangeNotices }

func (h DeliverInputChangeNoticeHandler) Handle(ctx context.Context, _ componenttask.Task, payload *agenttaskv1.DeliverInputChangeNoticeTaskV1) error {
	return h.recovery.DeliverInputChangeNotice(ctx, payload.GetWorkId(), agenttask.InputChangeOf(payload))
}

// RecoverySweep is the use case SweepRecoveryHandler delegates to.
type RecoverySweep interface {
	Sweep(ctx context.Context) error
}

// SweepRecoveryHandler wakes every unfinished obligation.
type SweepRecoveryHandler struct{ recovery RecoverySweep }

func (h SweepRecoveryHandler) Handle(ctx context.Context, _ componenttask.Task, _ *agenttaskv1.SweepRecoveryTaskV1) error {
	return h.recovery.Sweep(ctx)
}

// Recovery is every use case of Agent's recovery lane.
type Recovery interface {
	ExecutionReconciliation
	WorkRecovery
	WorkReclamation
	RemovedApplicationClose
	InputChangeNotices
	RecoverySweep
}

// BindRecovery binds a handler for each task of Agent's recovery lane, and
// drops the tasks of the types it no longer enqueues.
func BindRecovery(schemas *componenttask.SchemaRegistry, lane componenttask.Registrar, recovery Recovery) error {
	return errors.Join(
		componenttask.Bind(schemas, lane, agenttask.ReconcileExecution, ReconcileExecutionHandler{recovery}.Handle),
		componenttask.Bind(schemas, lane, agenttask.RecoverWork, RecoverWorkHandler{recovery}.Handle),
		componenttask.Bind(schemas, lane, agenttask.RequestWorkReclamation, RequestWorkReclamationHandler{recovery}.Handle),
		componenttask.Bind(schemas, lane, agenttask.CloseRemovedApplicationWork, CloseRemovedApplicationWorkHandler{recovery}.Handle),
		componenttask.Bind(schemas, lane, agenttask.DeliverInputChangeNotice, DeliverInputChangeNoticeHandler{recovery}.Handle),
		componenttask.Bind(schemas, lane, agenttask.SweepRecovery, SweepRecoveryHandler{recovery}.Handle),
		retire(lane, retiredRecoveryKinds),
	)
}

// BindPreparation binds a handler for each task of Agent's preparation lane,
// whose attempts may take minutes and so must not hold recovery workers: an
// execution's long step. It drops the tasks of the types it no longer
// enqueues.
func BindPreparation(schemas *componenttask.SchemaRegistry, lane componenttask.Registrar, recovery LongExecutionStep) error {
	return errors.Join(
		componenttask.Bind(schemas, lane, agenttask.RunLongExecutionStep, RunLongExecutionStepHandler{recovery}.Handle),
		retire(lane, retiredPreparationKinds),
	)
}
