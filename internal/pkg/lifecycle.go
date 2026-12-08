package pkg

import (
	"context"
	"errors"
	"log/slog"

	"github.com/go-jimu/components/lifecycle"
	"github.com/go-jimu/components/logging"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/messagebus"
	"github.com/talgent-work/workbench/internal/pkg/runtimes"
	"github.com/talgent-work/workbench/internal/pkg/taskqueue"
)

// fatalExitCode is the process exit code after a runtime stopped serving on
// its own; the restart picks its work up again.
const fatalExitCode = 1

// processRuntimes are what a process runs: the bounded contexts' runtimes and
// the entry points, each present as its modules provide it.
type processRuntimes struct {
	fx.In

	Runtimes  []runtimes.Runtime     `group:"runtimes"`
	Server    *connectrpc.HTTPServer `optional:"true"`
	Consumers []*messagebus.Consumer `group:"messagebus.consumers"`
	Lanes     []*taskqueue.Lane      `group:"taskqueue.lanes"`

	Shutdowner fx.Shutdowner
	Logger     *slog.Logger
}

// Lifecycle runs the process's runtimes in one lifecycle.Group that one Fx
// hook starts and shuts down. List it after every bounded context: Fx starts
// hooks in order and stops them in reverse, so the Group starts once every
// context's own hooks ran and its handlers are bound, and it has stopped
// before any of them, or any shared client such as a connection pool or the
// Kafka publisher, shuts down.
//
// The Group starts, in this order, and shuts down in reverse:
//
//  1. Each context's best-effort Domain Event dispatcher, so the Outbox can
//     hand it the events of the first commit.
//  2. Each context's Outbox Relay, which runs the records the first commits
//     hand it.
//  3. The purge loops of each context's Inbox and idempotency Guard.
//  4. The listener. The contexts composed in one process call each other's
//     procedures over loopback, so it accepts calls before the consumers and
//     lanes start and until they drained.
//  5. The entry points that take work: the message consumers, then the task
//     lanes.
//  6. Readiness, reported only once every entry point runs and withdrawn
//     first, so load balancers route to the process only while they run.
//
// So on stop, readiness is withdrawn, the consumers and lanes finish what
// runs, the listener drains, and only then do the Relays and dispatchers
// drain the events those raised; records a Relay leaves stay for the next
// run. A runtime that stops serving on its own, such as a consumer after a
// failed commit, shuts the process down with a failure exit code.
var Lifecycle = fx.Module("internal.pkg.lifecycle",
	fx.Invoke(func(lc fx.Lifecycle, in processRuntimes) error {
		group, err := newGroup(in)
		if err != nil {
			return err
		}
		lc.Append(fx.StartStopHook(group.Start, group.Shutdown))
		return nil
	}),
)

func newGroup(in processRuntimes) (*lifecycle.Group, error) {
	group := lifecycle.NewGroup(lifecycle.WithGroupOnFatal(func(name string, err error) {
		in.Logger.Error("runtime stopped serving; shutting down", slog.String("component", name), logging.Error(err))
		if shutdownErr := in.Shutdowner.Shutdown(fx.ExitCode(fatalExitCode)); shutdownErr != nil {
			in.Logger.Error("runtime could not shut the process down", logging.Error(shutdownErr))
		}
	}))
	var added []error
	add := func(name string, service lifecycle.Service) { added = append(added, group.Add(name, service)) }
	for _, runtime := range runtimes.Ordered(in.Runtimes) {
		add(runtime.Name, runtime.Service)
	}
	if in.Server != nil {
		add("connectrpc.listener", phase{start: in.Server.Listen, shutdown: in.Server.Close})
	}
	for _, consumer := range in.Consumers {
		add("messagebus."+consumer.Group, consumer)
	}
	for _, lane := range in.Lanes {
		add("taskqueue."+lane.Name(), phase{start: lane.Start, shutdown: lane.Stop})
	}
	if in.Server != nil {
		add("connectrpc.readiness", phase{start: in.Server.Ready, shutdown: in.Server.Withdraw})
	}
	return group, errors.Join(added...)
}

// phase is one start and its matching stop as a lifecycle.Service.
type phase struct {
	start, shutdown func(context.Context) error
}

func (p phase) Start(ctx context.Context) error    { return p.start(ctx) }
func (p phase) Shutdown(ctx context.Context) error { return p.shutdown(ctx) }
