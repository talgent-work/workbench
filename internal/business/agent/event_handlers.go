package agent

import (
	"context"
	"errors"
	"log/slog"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/message"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
)

// The names of Agent's must-run handlers. Each keys its handler's Outbox
// records, so it never changes.
const (
	handlerBeginExecution              = "agent.begin-execution"
	handlerRequestProcessExit          = "agent.request-process-exit"
	handlerRetireExecution             = "agent.retire-execution"
	handlerApplyExecutionReady         = "agent.apply-execution-ready"
	handlerApplyExecutionStartFailed   = "agent.apply-execution-start-failed"
	handlerApplyExecutionStartRejected = "agent.apply-execution-start-rejected"
	handlerApplyExecutionAbandoned     = "agent.apply-execution-start-abandoned"
	handlerApplyExecutionLost          = "agent.apply-execution-environment-lost"
	handlerApplyExecutionExited        = "agent.apply-execution-exited"
	handlerRecordCheckouts             = "agent.record-checkouts"
	handlerConfirmComputeRelease       = "agent.confirm-compute-release"
	handlerEndRevokedStreamAccess      = "agent.end-revoked-stream-access"
	handlerEndPrivateStreamAccess      = "agent.end-private-stream-access"
	handlerWakeClosureOnExecutionEnded = "agent.wake-closure-on-execution-ended"
	handlerWakeClosureOnClosing        = "agent.wake-closure-on-closing"
	handlerRequestWorkReclamation      = "agent.request-work-reclamation"
	handlerCloseRemovedApplicationWork = "agent.close-removed-application-works"
)

// OutboxTag names Agent's Outbox for RecoveryModule, which binds the
// handlers that wake recovery.
const OutboxTag = `name:"agent"`

// eventHandlers binds every handler of Agent's Domain Events to Agent's
// Outbox, which Agent's use cases dispatch their events to.
var eventHandlers = fx.Options(
	fx.Provide(fx.Annotate(func(ob *outbox.Outbox) *outbox.Outbox { return ob }, fx.ResultTags(OutboxTag))),
	fx.Provide(newTransactions),
	fx.Provide(fx.Annotate(command.NewWorkAccessWithdrawals, fx.As(fx.Self())), fx.Private),
	fx.Invoke(bindEventHandlers),
)

type eventHandlerDependencies struct {
	fx.In
	Outbox       *outbox.Outbox
	Coordination *command.ExecutionCoordination
	Withdrawals  *command.WorkAccessWithdrawals
	Publisher    message.Publisher
	Logger       *slog.Logger
}

// bindEventHandlers binds the Policies between a Work and its execution,
// the end of revoked stream access, and every publication.
func bindEventHandlers(in eventHandlerDependencies) error {
	ob, logger := in.Outbox, in.Logger
	begin := eventhandler.NewBeginExecution(in.Coordination)
	exit := eventhandler.NewRequestProcessExit(in.Coordination)
	retire := eventhandler.NewRetireExecution(in.Coordination)
	reports := eventhandler.NewApplyExecutionReport(in.Coordination)
	checkouts := eventhandler.NewRecordCheckouts(in.Coordination)
	releases := eventhandler.NewConfirmComputeRelease(in.Coordination)
	withdrawals := eventhandler.NewWorkAccessWithdrawals(in.Withdrawals)
	return errors.Join(
		bindHandler(ob, logger, handlerBeginExecution, begin.Handle),
		bindHandler(ob, logger, handlerRequestProcessExit, exit.Handle),
		bindHandler(ob, logger, handlerRetireExecution, retire.Handle),
		bindHandler(ob, logger, handlerApplyExecutionReady, reports.Ready),
		bindHandler(ob, logger, handlerApplyExecutionStartFailed, reports.StartFailed),
		bindHandler(ob, logger, handlerApplyExecutionStartRejected, reports.StartRejected),
		bindHandler(ob, logger, handlerApplyExecutionAbandoned, reports.StartAbandoned),
		bindHandler(ob, logger, handlerApplyExecutionLost, reports.EnvironmentLost),
		bindHandler(ob, logger, handlerApplyExecutionExited, reports.Exited),
		bindHandler(ob, logger, handlerRecordCheckouts, checkouts.Handle),
		bindHandler(ob, logger, handlerConfirmComputeRelease, releases.Handle),
		bindHandler(ob, logger, handlerEndRevokedStreamAccess, withdrawals.ShareRevoked),
		bindHandler(ob, logger, handlerEndPrivateStreamAccess, withdrawals.MadePrivate),
		publication.Bind(ob, in.Publisher),
	)
}

type recoveryHandlerDependencies struct {
	fx.In
	Outbox   *outbox.Outbox `name:"agent"`
	Recovery eventhandler.WorkRecovery
	Removed  eventhandler.RemovedApplicationWorks
	Logger   *slog.Logger
}

// bindRecoveryHandlers binds the handlers whose effect is a recovery task:
// the consequences of closing a Work, its reclamation request, and the
// closes of a removed Application's Works.
func bindRecoveryHandlers(in recoveryHandlerDependencies) error {
	closures := eventhandler.NewWorkClosures(in.Recovery)
	reclamations := eventhandler.NewWorkReclamations(in.Recovery)
	removed := eventhandler.NewRemovedApplicationCloses(in.Removed)
	return errors.Join(
		bindHandler(in.Outbox, in.Logger, handlerWakeClosureOnExecutionEnded, closures.ExecutionEnded),
		bindHandler(in.Outbox, in.Logger, handlerWakeClosureOnClosing, closures.ClosingEntered),
		bindHandler(in.Outbox, in.Logger, handlerRequestWorkReclamation, reclamations.Handle),
		bindHandler(in.Outbox, in.Logger, handlerCloseRemovedApplicationWork, removed.Handle),
	)
}

func bindHandler[E event.Event](ob *outbox.Outbox, logger *slog.Logger, name string, handle func(context.Context, E) error) error {
	return outbox.Bind(ob, name, handle, eventbus.Logged(logger, name))
}
