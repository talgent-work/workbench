// Package taskqueue runs the task lanes on Asynq: one named lane per kind of
// deferred work, each with its own Redis settings, worker, scheduler and keyed
// enqueuer. Bounded contexts bind their task handlers to their lane's
// registrar with task.Bind and contribute periodic tasks under their lane's
// tags, all before the process starts; pkg.Lifecycle starts and stops every
// lane.
package taskqueue

import (
	"log/slog"

	"github.com/go-jimu/components/observe"
	componenttask "github.com/go-jimu/components/task"
	"go.uber.org/fx"
)

// LanesTag collects every lane, for pkg.Lifecycle to start and stop.
const LanesTag = `group:"taskqueue.lanes"`

// Module owns the lane named name; process composition supplies its Option
// under the same name, and may supply an observe.Propagator, which carries a
// task's trace from its enqueue to its handler. Its enqueuer, coalescing,
// schema registry and registrar are named; Bind selects them for one bounded
// context. Periodic tasks tagged for another lane are not scheduled by this
// one.
func Module(name string) fx.Option {
	tag := LaneTag(name)
	return fx.Module("internal.pkg.taskqueue."+name,
		fx.Provide(
			fx.Annotate(componenttask.NewSchemaRegistry, fx.ResultTags(tag)),
			fx.Annotate(NewEnqueuer, fx.ParamTags(tag, "", `optional:"true"`), fx.ResultTags(tag)),
			fx.Annotate(NewCoalescing, fx.ParamTags(tag, tag, ""), fx.ResultTags(tag)),
			fx.Annotate(
				func(option Option, logger *slog.Logger, propagator observe.Propagator, periodic []componenttask.Periodic) (*Lane, error) {
					return NewLane(name, option, logger, propagator, periodic)
				},
				fx.ParamTags(tag, "", `optional:"true"`, groupTag(periodicTaskGroup(name), false)),
				fx.ResultTags(tag),
			),
			fx.Annotate(func(lane *Lane) *Lane { return lane }, fx.ParamTags(tag), fx.ResultTags(LanesTag)),
			fx.Annotate(func(lane *Lane) componenttask.Registrar { return lane }, fx.ParamTags(tag), fx.ResultTags(tag)),
		),
	)
}

// Bind gives a business module access to its selected lane's enqueuer,
// coalescing, schemas and registrar without exporting an ambiguous
// process-wide default.
func Bind(name string) fx.Option {
	tag := LaneTag(name)
	return fx.Provide(
		fx.Annotate(func(client componenttask.Enqueuer) componenttask.Enqueuer { return client }, fx.ParamTags(tag)),
		fx.Annotate(func(coalescing *Coalescing) *Coalescing { return coalescing }, fx.ParamTags(tag)),
		fx.Annotate(func(registry *componenttask.SchemaRegistry) *componenttask.SchemaRegistry { return registry }, fx.ParamTags(tag)),
		fx.Annotate(func(registrar componenttask.Registrar) componenttask.Registrar { return registrar }, fx.ParamTags(tag)),
		fx.Private,
	)
}
