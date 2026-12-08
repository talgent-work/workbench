// Package eventbus builds each bounded context's Domain Event dispatchers:
// the Outbox on the context's database, which its use cases dispatch to
// inside their transaction, and, for a context with best-effort handlers,
// the in-memory dispatcher the Outbox hands every committed event; and the
// execution log of those handlers. pkg.Lifecycle starts both before the
// entry points that raise events, and shuts them down after those stopped.
package eventbus

import (
	"context"
	"log/slog"
	"reflect"
	"time"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/inmem"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// handlerTimeout bounds one handler call.
const handlerTimeout = 30 * time.Second

// NewDispatcher returns a context's dispatcher. Events with no subscriber are
// expected, such as a fact only another context reacts to, and logged at Debug.
func NewDispatcher(logger *slog.Logger) *inmem.Dispatcher {
	return inmem.New(
		inmem.WithLogger(logger),
		inmem.WithHandlerTimeout(handlerTimeout),
		inmem.WithUnhandledEventHandler(func(unhandled inmem.UnhandledContext) {
			logger.Debug("domain event has no subscriber", slog.String("event_kind", string(unhandled.Event.Kind())))
		}),
	)
}

// BestEffort provides, inside the module of the bounded context named name,
// that context's best-effort dispatcher, private to the module, and runs it
// in pkg.Lifecycle. Its handlers subscribe to the *inmem.Dispatcher; the
// context's Outbox hands it every committed event.
func BestEffort(name string) fx.Option {
	return fx.Options(
		fx.Provide(fx.Private, NewDispatcher),
		fx.Provide(fx.Annotate(func(d *inmem.Dispatcher) runtimes.Runtime {
			return runtimes.Runtime{Name: name + ".eventbus", Stage: runtimes.Dispatcher, Service: d}
		}, fx.ResultTags(runtimes.Tag))),
	)
}

// Logging logs each completed Handle at Debug, as the go-jimu components log
// a unit of work that succeeded. A panic propagates to the dispatcher, which
// recovers and reports it.
func Logging(logger *slog.Logger, next event.Handler) event.Handler {
	return logging{logger: logger, next: next, name: reflect.TypeOf(next).String()}
}

type logging struct {
	logger *slog.Logger
	next   event.Handler
	name   string
}

func (h logging) Listening() []event.Kind { return h.next.Listening() }

func (h logging) Handle(ctx context.Context, ev event.Event) {
	start := time.Now()
	h.next.Handle(ctx, ev)
	h.logger.LogAttrs(ctx, slog.LevelDebug, "domain event handled",
		slog.String("event_kind", string(ev.Kind())),
		slog.String("event_handler", h.name),
		slog.Int64("elapsed_ms", time.Since(start).Milliseconds()))
}
