package eventhandler

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-jimu/components/event/outbox"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// The Policies between a Work and its AgentExecution, each a must-run
// handler of the event that asks for it. Each delegates to one use case of
// command.ExecutionCoordination, a reconciler: it reads both Roots as they
// are now and saves a changed Root under its version check, so a repeated,
// late or reordered event changes nothing more. A failure goes back to the
// Relay, which retries it; the recovery sweep, which coordinates every
// unfinished Work, remains the last resort.

// Coordination is the use cases the Policies delegate to.
type Coordination interface {
	BeginExecution(ctx context.Context, workID string) error
	RequestProcessExit(ctx context.Context, workID string) error
	RetireExecution(ctx context.Context, workID string) error
	ApplyExecutionReports(ctx context.Context, workID string) error
	RecordCheckouts(ctx context.Context, workID string) error
}

var _ Coordination = (*command.ExecutionCoordination)(nil)

// BeginExecution begins the AgentExecution of an admitted start (Begin
// execution).
type BeginExecution struct{ coordination Coordination }

func NewBeginExecution(c Coordination) *BeginExecution { return &BeginExecution{coordination: c} }

func (h *BeginExecution) Handle(ctx context.Context, admitted domain.WorkStartAdmitted) error {
	return disposition(h.coordination.BeginExecution(ctx, admitted.WorkID))
}

// RequestProcessExit records a Work's request that its process exit on its
// execution (Request process exit).
type RequestProcessExit struct{ coordination Coordination }

func NewRequestProcessExit(c Coordination) *RequestProcessExit {
	return &RequestProcessExit{coordination: c}
}

func (h *RequestProcessExit) Handle(ctx context.Context, requested domain.WorkStopRequested) error {
	return disposition(h.coordination.RequestProcessExit(ctx, requested.WorkID))
}

// RetireExecution retires a Work's execution once its execution ended
// (Retire execution).
type RetireExecution struct{ coordination Coordination }

func NewRetireExecution(c Coordination) *RetireExecution { return &RetireExecution{coordination: c} }

func (h *RetireExecution) Handle(ctx context.Context, requested domain.WorkComputeReleaseRequested) error {
	return disposition(h.coordination.RetireExecution(ctx, requested.WorkID))
}

// ApplyExecutionReport applies an execution's report of its run to its Work
// (Apply execution report), one method per report. Each applies every report
// the execution made, in order, so reports of one transaction need no record
// of their own order.
type ApplyExecutionReport struct{ coordination Coordination }

func NewApplyExecutionReport(c Coordination) *ApplyExecutionReport {
	return &ApplyExecutionReport{coordination: c}
}

func (h *ApplyExecutionReport) Ready(ctx context.Context, e domain.ExecutionReady) error {
	return h.apply(ctx, e.WorkID)
}

func (h *ApplyExecutionReport) StartFailed(ctx context.Context, e domain.ExecutionStartFailed) error {
	return h.apply(ctx, e.WorkID)
}

func (h *ApplyExecutionReport) StartRejected(ctx context.Context, e domain.ExecutionStartRejected) error {
	return h.apply(ctx, e.WorkID)
}

func (h *ApplyExecutionReport) StartAbandoned(ctx context.Context, e domain.ExecutionStartAbandoned) error {
	return h.apply(ctx, e.WorkID)
}

func (h *ApplyExecutionReport) EnvironmentLost(ctx context.Context, e domain.ExecutionEnvironmentLost) error {
	return h.apply(ctx, e.WorkID)
}

func (h *ApplyExecutionReport) Exited(ctx context.Context, e domain.ExecutionExited) error {
	return h.apply(ctx, e.WorkID)
}

func (h *ApplyExecutionReport) apply(ctx context.Context, workID string) error {
	return disposition(h.coordination.ApplyExecutionReports(ctx, workID))
}

// RecordCheckouts records an execution's checkout outcomes on its Work
// (Record checkouts).
type RecordCheckouts struct{ coordination Coordination }

func NewRecordCheckouts(c Coordination) *RecordCheckouts { return &RecordCheckouts{coordination: c} }

func (h *RecordCheckouts) Handle(ctx context.Context, ended domain.ExecutionCheckoutsEnded) error {
	return disposition(h.coordination.RecordCheckouts(ctx, ended.WorkID))
}

// ConfirmComputeRelease applies an execution's release to its Work (Confirm
// compute release).
type ConfirmComputeRelease struct{ coordination Coordination }

func NewConfirmComputeRelease(c Coordination) *ConfirmComputeRelease {
	return &ConfirmComputeRelease{coordination: c}
}

func (h *ConfirmComputeRelease) Handle(ctx context.Context, released domain.ExecutionReleasedEvent) error {
	return disposition(h.coordination.ApplyExecutionReports(ctx, released.WorkID))
}

// disposition fails the record of an event whose Work no longer exists, which
// every retry would find again; any other error is retried.
func disposition(err error) error {
	if errors.Is(err, domain.ErrWorkNotFound) {
		return fmt.Errorf("%w: %w", outbox.ErrPermanent, err)
	}
	return err
}
