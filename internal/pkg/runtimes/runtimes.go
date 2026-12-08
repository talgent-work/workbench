// Package runtimes names what a bounded context runs in the background, so
// pkg.Lifecycle can run it in the process's one lifecycle.Group: a context
// provides each of its runtimes under Tag, and pkg.Lifecycle starts them by
// Stage, before the entry points, and shuts them down after the entry points
// stopped.
package runtimes

import (
	"cmp"
	"slices"

	"github.com/go-jimu/components/lifecycle"
)

// Tag collects the runtimes of every bounded context for pkg.Lifecycle.
const Tag = `group:"runtimes"`

// Stage is when a runtime starts relative to the others: in Stage order, each
// before the entry points, which may raise Domain Events from their first
// request. Shutdown runs in reverse.
type Stage int

const (
	// Dispatcher is a context's best-effort Domain Event dispatcher, which an
	// Outbox hands every committed event, so it starts first and drains last.
	Dispatcher Stage = iota + 1
	// Relay is a context's Outbox Relay, which runs the records a commit
	// hands it and those left by an earlier run.
	Relay
	// Retention is the purge loop of a context's Inbox or idempotency Guard.
	Retention
)

// Runtime is one runtime of a bounded context. Name identifies it in logs and
// fatal reports, such as "agent.outbox".
type Runtime struct {
	Name    string
	Stage   Stage
	Service lifecycle.Service
}

// Runner adapts a blocking Runner, such as an Outbox Relay or a purge loop,
// into a Runtime: its Start returns once Run serves, and a Run that returns
// before Shutdown stops the process (see pkg.Lifecycle).
func Runner(name string, stage Stage, runner lifecycle.Runner, opts ...lifecycle.AdaptOption) Runtime {
	return Runtime{Name: name, Stage: stage, Service: lifecycle.Adapt(name, runner, opts...)}
}

// Ordered returns the runtimes in the order they start: by Stage, then by
// Name, so a process starts them the same way every time.
func Ordered(all []Runtime) []Runtime {
	ordered := slices.Clone(all)
	slices.SortStableFunc(ordered, func(a, b Runtime) int {
		return cmp.Or(cmp.Compare(a.Stage, b.Stage), cmp.Compare(a.Name, b.Name))
	})
	return ordered
}
