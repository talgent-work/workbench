package command

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// longStep reports a step that may wait minutes: the creation's submission,
// which waits for the environment to be ready or to fail, and preparation.
// Such a step is taken by RunLongStep on its own workers, so it never delays
// the short steps of the same or any other execution.
func longStep(kind domain.ExecutionStepKind) bool {
	return kind == domain.StepSubmitCreation || kind == domain.StepPrepare
}

// launchTimeout bounds starting the Harness and connecting it.
const launchTimeout = 30 * time.Second

// longStepsPerRun bounds the long steps one run takes: the creation's
// submission, then the preparation that a reconciliation made due while the
// creation awaited its answer, whose wake of the long step met this run and
// was handed to it. A wake handed over after this run decided for the last
// time runs the long step again once this run ends.
const longStepsPerRun = 2

// RunLongStep takes the long steps the execution's current facts call for, if
// any, deciding again after each; a step no longer decided is not taken.
func (h *ReconcileExecutionHandler) RunLongStep(ctx context.Context, executionID string) error {
	for range longStepsPerRun {
		execution, decision, _, err := h.decide(ctx, executionID)
		if err != nil || execution == nil {
			return err
		}
		i := slices.IndexFunc(decision.Steps, func(step domain.ExecutionStep) bool { return longStep(step.Kind) })
		if i < 0 {
			return nil
		}
		switch decision.Steps[i].Kind {
		case domain.StepSubmitCreation:
			if err := h.submit(ctx, execution); err != nil {
				return err
			}
		case domain.StepPrepare:
			return h.prepare(ctx, execution)
		}
	}
	return nil
}

// submit fixes the environment's specification with what Application
// obtained from other authorities, on a Cloud the Mount Grants Storage issues
// for exactly the Work's located layout and the access of the Work's selected
// repositories, records the submission, and only then submits the creation
// once, waiting for its answer (Single creation). Its answer is
// recorded: a created environment is bound unless one is already, and a
// definite refusal or failure rejects a start that bound nothing (Creation
// refusal). A lost answer is returned and the creation is never sent again;
// observation and the Startup Deadline decide the start (Lost creation
// answer).
func (h *ReconcileExecutionHandler) submit(ctx context.Context, execution *domain.AgentExecution) error {
	supply, err := h.supplies.creation(ctx, execution)
	if err != nil {
		return h.failed(ctx, execution.ID, "obtaining the environment's mounts and repository access", err)
	}
	if err := h.environments.PrepareCreation(ctx, execution, supply); err != nil {
		return h.failed(ctx, execution.ID, "specifying the execution environment", err)
	}
	submitting, err := execution.RecordSubmission(h.now(), h.creationWaits)
	if err != nil || !submitting {
		return err
	}
	if err := CommitExecution(ctx, h.tx, h.executions, execution); err != nil {
		return err
	}
	submitted, err := h.executions.Get(ctx, execution.ID)
	if err != nil {
		return err
	}
	answer, err := h.environments.SubmitCreation(ctx, submitted)
	if err != nil {
		return h.failed(ctx, submitted.ID, "creating the execution environment", err)
	}
	return h.record(ctx, submitted.ID, func(execution *domain.AgentExecution) (bool, error) {
		return execution.RecordCreationAnswer(answer)
	})
}

// failed records a failed attempt at a long step. A definite failure, which
// no retry can change, ends the start at once naming its cause, and nothing
// is left to retry. Any other failure is returned for its task's bounded
// retry, its step recorded as the start's latest setback, so a start that
// misses its Startup Deadline names what kept failing. The recorded cause
// names the step and the class of failure, or the cause the failure names
// for its setback, only: the error itself may carry what the Work's owners
// must not see, and goes to the log.
func (h *ReconcileExecutionHandler) failed(ctx context.Context, executionID, step string, err error) error {
	if cause, definite := domain.DefiniteStartCause(err); definite {
		return h.record(ctx, executionID, func(execution *domain.AgentExecution) (bool, error) {
			return execution.FailDefinitely(step + ": " + cause), nil
		})
	}
	if ctx.Err() != nil || errors.Is(err, ErrEnvironmentActionRefused) {
		return err
	}
	setback := step + " failed"
	if cause, named := domain.StartSetbackCause(err); named {
		setback = step + ": " + cause
	} else if errors.Is(err, context.DeadlineExceeded) {
		setback = step + " timed out"
	}
	return errors.Join(err, h.record(ctx, executionID, func(execution *domain.AgentExecution) (bool, error) {
		return execution.RecordStartupSetback(setback), nil
	}))
}

// prepare sees the in-environment preparation (Plugins, then the repositories
// the run checks out) through to its exit, no later than the Startup
// Deadline, recording its Plugins' installation and its checkout outcomes
// with its end, then launches the Harness and connects it, each outcome
// recorded before the next, so the Harness starts only once every remaining
// repository has an outcome. A start past its deadline launches
// nothing; the execution records its failure.
func (h *ReconcileExecutionHandler) prepare(ctx context.Context, execution *domain.AgentExecution) error {
	executionID := execution.ID
	deadline := execution.StartupDeadlineAt()
	if !h.now().Before(deadline) {
		return nil
	}
	bounded, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if !execution.Process.PreparationEnded {
		report, err := h.environments.Prepare(bounded, execution, h.holding(execution))
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && bounded.Err() != nil {
			// The Startup Deadline passed while it prepared; the execution's
			// next reconciliation records the failure.
			return nil
		}
		if err != nil {
			return h.failed(ctx, executionID, "preparing the execution environment", err)
		}
		if err := h.record(ctx, executionID, func(execution *domain.AgentExecution) (bool, error) {
			return execution.RecordPreparation(report)
		}); err != nil {
			return err
		}
		if execution, err = h.executions.Get(ctx, executionID); err != nil {
			return err
		}
	}
	launch, release := context.WithTimeout(ctx, launchTimeout)
	defer release()
	harness, err := h.environments.Launch(launch, execution, h.holding(execution))
	if err != nil {
		return h.failed(ctx, executionID, "launching the Harness", err)
	}
	launched := false
	if err := h.record(ctx, executionID, func(execution *domain.AgentExecution) (bool, error) {
		changed, err := execution.RecordLaunch(harness)
		launched = changed
		return changed, err
	}); err != nil || !launched {
		// An uncertain or refused record leaves the launched process to its
		// environment's deletion; it is never connected.
		return err
	}
	if execution, err = h.executions.Get(ctx, executionID); err != nil {
		return err
	}
	if err := h.environments.Connect(launch, execution); err != nil {
		return h.failed(ctx, executionID, "connecting the Harness", err)
	}
	return nil
}
