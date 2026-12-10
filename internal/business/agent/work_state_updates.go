package agent

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/go-jimu/components/logging"

	domainevent "github.com/go-jimu/components/event"
	"github.com/go-jimu/components/transaction"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure"
	"github.com/talgent-work/workbench/internal/business/agent/transport/connectrpc"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
)

// committedWorks is Work persistence as Agent's use cases save to it, in
// the transaction each use case opens with its events (command.Transactions).
// It saves only in a transaction, and registers what follows a committed
// change on it: the Work's live frame is published and its recovery woken,
// each best effort, since a frame lost is made up when a reader reconnects,
// and a wake lost by the recovery sweep.
type committedWorks struct {
	*infrastructure.AgentWorkRepository
	*workStateUpdates
}

// errSavedOutsideTransaction reports a Root saved outside a use case's
// transaction, where the events it recorded would never be dispatched.
var errSavedOutsideTransaction = errors.New("agent: a Root is saved only in a use case's transaction")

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

func newCommittedWorks(db *jimuxorm.DB, now func() time.Time, updates *workStateUpdates) *committedWorks {
	return &committedWorks{AgentWorkRepository: infrastructure.NewAgentWorkRepository(db, now), workStateUpdates: updates}
}

func (r *committedWorks) Save(ctx context.Context, work *domain.AgentWork) error {
	if !transaction.InTransaction(ctx) {
		return errSavedOutsideTransaction
	}
	if err := r.AgentWorkRepository.Save(ctx, work); err != nil {
		return err
	}
	return transaction.AfterCommit(ctx, func(ctx context.Context) { r.workCommitted(ctx, work.ID) })
}

// transactions is Agent's database as its use cases commit to it: a use
// case's transaction, which an Inbox's joins, and the Outbox its events are
// dispatched to in that transaction.
type transactions struct {
	db     *jimuxorm.DB
	events domainevent.Dispatcher
}

func newTransactions(db *jimuxorm.DB, events domainevent.Dispatcher) command.Transactions {
	return transactions{db: db, events: events}
}

func (t transactions) Within(ctx context.Context, fn func(context.Context) error) error {
	return t.db.Manager().WithinOrJoin(ctx, fn)
}

func (t transactions) Dispatch(ctx context.Context, events ...domain.Event) error {
	dispatched := make([]domainevent.Event, len(events))
	for i, e := range events {
		dispatched[i] = e
	}
	return t.events.DispatchAll(ctx, dispatched)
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
		r.logger.WarnContext(ctx, "publish committed Session state failed", slog.String("agent_work_id", id), logging.Error(err))
	}
}
