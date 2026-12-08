package agent

import (
	"context"
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/go-jimu/components/transaction"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/execution"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/sealing"
)

// committedExecutions decorates AgentExecution persistence at composition: a
// save and the dispatch of the events the execution recorded run in one
// transaction of Agent's database, which a caller's transaction joins, so
// its reports reach its Work through the Outbox at least once. After the
// commit, its reconciliation is woken and its Work's state, whose startup
// progress the execution's facts show, is published, each best effort: a
// lost wake is made up by the recovery sweep, which reconciles every
// unfinished execution.
type committedExecutions struct {
	*execution.AgentExecutionRepository
	updates *workStateUpdates
	db      *jimuxorm.DB
	events  domainevent.Dispatcher
	// wake is wired by RecoveryModule; without it a commit only publishes
	// its Work's state.
	wake func(context.Context, string)
}

func newCommittedExecutions(db *jimuxorm.DB, sealer *sealing.Sealer, now func() time.Time, updates *workStateUpdates, events domainevent.Dispatcher) *committedExecutions {
	return &committedExecutions{AgentExecutionRepository: execution.NewAgentExecutionRepository(db, sealer, now), updates: updates, db: db, events: events}
}

func (r *committedExecutions) Save(ctx context.Context, e *domain.AgentExecution) error {
	return r.db.Manager().WithinOrJoin(ctx, func(ctx context.Context) error {
		if err := r.AgentExecutionRepository.Save(ctx, e); err != nil {
			return err
		}
		if err := dispatchRecorded(ctx, r.events, e.Events); err != nil {
			return err
		}
		return transaction.AfterCommit(ctx, func(ctx context.Context) {
			r.updates.publish(ctx, e.WorkID)
			wake(ctx, r.wake, e.ID)
		})
	})
}
