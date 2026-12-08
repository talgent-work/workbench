package agent

import (
	"context"
	"log/slog"
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/go-jimu/components/transaction"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/talgent-work/workbench/internal/business/agent/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure"
	"github.com/talgent-work/workbench/internal/business/agent/transport/connectrpc"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
)

// committedWorks decorates Work persistence at composition: a save and the
// dispatch of the events the Work recorded run in one transaction of Agent's
// database, which a caller's transaction joins, so the change and the Outbox
// records of its events commit or roll back together, and a dispatch error
// fails the save. After the commit, the Work's live frame is published and
// its recovery woken, each best effort: a frame lost is made up when a
// reader reconnects, and a wake lost by the recovery sweep.
type committedWorks struct {
	*infrastructure.AgentWorkRepository
	*workStateUpdates
	db     *jimuxorm.DB
	events domainevent.Dispatcher
}

type workStateUpdates struct {
	reader query.WorkQueryRepository
	stream eventhandler.LiveStreamPort
	logger *slog.Logger
	// Recovery wakes are wired by RecoveryModule; without it a commit only
	// publishes its live frame.
	wakeWork func(context.Context, string)
}

func newWorkStateUpdates(reader query.WorkQueryRepository, stream eventhandler.LiveStreamPort, logger *slog.Logger) *workStateUpdates {
	return &workStateUpdates{reader: reader, stream: stream, logger: logger}
}

// newLiveStreamPublisher frames a Work's state as a reader's admission does.
func newLiveStreamPublisher(conn *pkgnats.LazyConn) (*infrastructure.LiveStreamPublisher, error) {
	return infrastructure.NewLiveStreamPublisher(conn, connectrpc.WorkStateFrame)
}

func newCommittedWorks(db *jimuxorm.DB, now func() time.Time, updates *workStateUpdates, events domainevent.Dispatcher) *committedWorks {
	return &committedWorks{AgentWorkRepository: infrastructure.NewAgentWorkRepository(db, now), workStateUpdates: updates, db: db, events: events}
}

func (r *committedWorks) Save(ctx context.Context, work *domain.AgentWork) error {
	return r.db.Manager().WithinOrJoin(ctx, func(ctx context.Context) error {
		if err := r.AgentWorkRepository.Save(ctx, work); err != nil {
			return err
		}
		if err := dispatchRecorded(ctx, r.events, work.Events); err != nil {
			return err
		}
		return transaction.AfterCommit(ctx, func(ctx context.Context) { r.workCommitted(ctx, work.ID) })
	})
}

// dispatchRecorded dispatches the events a Root recorded, in the transaction
// ctx is in.
func dispatchRecorded(ctx context.Context, events domainevent.Dispatcher, recorded domain.EventCollection) error {
	if recorded == nil || recorded.Len() == 0 {
		return nil
	}
	return events.DispatchAll(ctx, recorded.Drain())
}

// workCommitted follows a committed Work change: its live frame, and the
// Work's recovery, whose obligations follow the Work.
func (r *workStateUpdates) workCommitted(ctx context.Context, id string) {
	r.publish(ctx, id)
	wake(ctx, r.wakeWork, id)
}

func wake(ctx context.Context, fn func(context.Context, string), id string) {
	if fn != nil {
		fn(ctx, id)
	}
}

func (r *workStateUpdates) publish(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	state, err := r.reader.GetWorkView(ctx, id)
	if err == nil {
		err = r.stream.PublishWorkState(ctx, state)
	}
	if err != nil {
		r.logger.WarnContext(ctx, "publish committed Session state failed", slog.String("agent_work_id", id), slog.Any("error", err))
	}
}
