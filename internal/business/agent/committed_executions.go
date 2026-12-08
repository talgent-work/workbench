package agent

import (
	"context"
	"time"

	"github.com/go-jimu/components/transaction"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/execution"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/sealing"
)

// committedExecutions is AgentExecution persistence as Agent's use cases
// save to it, in the transaction each opens with its events. It saves only in
// a transaction, and registers what follows a committed change on it: the
// execution's reconciliation is woken and its Work's state, whose startup
// progress the execution's facts show, is published, each best effort: a
// lost wake is made up by the recovery sweep, which reconciles every
// unfinished execution.
type committedExecutions struct {
	*execution.AgentExecutionRepository
	updates *workStateUpdates
	// wake is wired by RecoveryModule; without it a commit only publishes
	// its Work's state.
	wake func(context.Context, string)
}

func newCommittedExecutions(db *jimuxorm.DB, sealer *sealing.Sealer, now func() time.Time, updates *workStateUpdates) *committedExecutions {
	return &committedExecutions{AgentExecutionRepository: execution.NewAgentExecutionRepository(db, sealer, now), updates: updates}
}

func (r *committedExecutions) Save(ctx context.Context, e *domain.AgentExecution) error {
	if !transaction.InTransaction(ctx) {
		return errSavedOutsideTransaction
	}
	if err := r.AgentExecutionRepository.Save(ctx, e); err != nil {
		return err
	}
	return transaction.AfterCommit(ctx, func(ctx context.Context) {
		r.updates.publish(ctx, e.WorkID)
		wake(ctx, r.wake, e.ID)
	})
}
