// Package eventbus builds each bounded context's one Domain Event
// dispatcher: the Outbox on the context's database. A use case dispatches to
// it inside its transaction; every handler of a Domain Event is must-run,
// bound to the Outbox under a stable name, and its Relay runs the handler
// after commit until it succeeds. pkg.Lifecycle starts each Relay before the
// entry points that raise events, and shuts it down after those stopped;
// records a Relay leaves run on its next start.
package eventbus

import (
	"context"
	"log/slog"
	"time"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/logging"
)

// Logged logs each run of a must-run handler at Debug, as the go-jimu
// components log a unit of work, with its event, its handler, the time it
// took and its error; the Relay logs every failure and its retry at Warn.
func Logged(logger *slog.Logger, handler string) outbox.HandlerOption {
	return outbox.WithMiddleware(func(next outbox.HandleFunc) outbox.HandleFunc {
		return func(ctx context.Context, ev event.Event) error {
			start := time.Now()
			err := next(ctx, ev)
			attrs := []slog.Attr{
				slog.String("event_kind", string(ev.Kind())),
				slog.String("event_handler", handler),
				slog.Int64("elapsed_ms", time.Since(start).Milliseconds()),
			}
			if err != nil {
				attrs = append(attrs, logging.Error(err))
			}
			logger.LogAttrs(ctx, slog.LevelDebug, "domain event handled", attrs...)
			return err
		}
	})
}
