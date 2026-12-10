package agent

import (
	"log/slog"
	"time"

	"go.uber.org/fx"

	"github.com/go-jimu/components/message"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/transport/messagehandler"
	"github.com/talgent-work/workbench/internal/pkg/messagebus"
)

// DeskAssignmentConfig names Agent's own consumer group for Computer's Desk
// Assigned messages, so their progress never depends on another module's
// consumers.
type DeskAssignmentConfig struct {
	ConsumerGroup string `json:"consumer-group" yaml:"consumer-group" toml:"consumer-group"`
}

// Validate admits every section: an empty consumer group takes the default
// group.
func (c DeskAssignmentConfig) Validate() error { return nil }

const defaultDeskAssignmentGroup = "agent-desk-assignments"

// DeskAssignmentModule consumes the Desk Assigned Published Fact and seats
// the execution whose Desk was seated, once per message in Agent's Inbox; a
// fact that overtook the commit of its execution is seated again after a
// short wait. Without it, the execution's reconciliation still finds the
// seated Desk by asking Computer. It requires Module, whose Inbox it uses,
// and the process's message bus Option.
var DeskAssignmentModule = fx.Module("agent.desk_assignments",
	fx.Provide(func() func() time.Time { return time.Now }, fx.Private),
	fx.Provide(newSeatExecutionHandler, fx.Private),
	fx.Provide(fx.Annotate(newDeskAssignmentConsumer, fx.ResultTags(messagebus.ConsumerTag))),
)

func newDeskAssignmentConsumer(cfg DeskAssignmentConfig, bus messagebus.Option, payloads *message.PayloadRegistry, seating *command.SeatExecutionHandler, logger *slog.Logger) (*messagebus.Consumer, error) {
	assigned := messagehandler.NewDeskAssignedHandler(seating)
	return messagebus.NewConsumer(bus, consumerGroup(cfg.ConsumerGroup, defaultDeskAssignmentGroup), payloads, logger, func(s message.Subscriber) error {
		return message.Bind(payloads, s, assigned.Handle)
	})
}

// newSeatExecutionHandler seats executions in Agent's Inbox, so each Desk
// Assigned applies once.
func newSeatExecutionHandler(now func() time.Time, executions domain.AgentExecutionRepository, tx command.Transactions, ib inboxIn) *command.SeatExecutionHandler {
	return command.NewSeatExecutionHandler(now, executions, ib.Inbox, tx, deskNotHeldWait)
}

// deskNotHeldWait is how long a Desk Assigned that overtook the commit of the
// start that took its Desk waits before it is seated again.
const deskNotHeldWait = time.Second
