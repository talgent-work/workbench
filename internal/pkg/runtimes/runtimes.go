// Package runtimes names what a bounded context runs in the background, so
// pkg.Lifecycle can run it in the process's one lifecycle.Group: a context
// provides each of its runtimes under Tag, and pkg.Lifecycle starts them by
// Stage, before the entry points, and shuts them down after the entry points
// stopped.
package runtimes

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/go-jimu/components/lifecycle"
	"github.com/samber/oops"
)

// Tag collects the runtimes of every bounded context for pkg.Lifecycle.
const Tag = `group:"runtimes"`

// Stage is when a runtime starts relative to the others: in Stage order, each
// before the entry points, which may raise Domain Events from their first
// request. Shutdown runs in reverse.
type Stage int

const (
	// Relay is a context's Outbox Relay, which runs the records a commit
	// hands it and those left by an earlier run, so it starts first and
	// stops last.
	Relay Stage = iota + 1
	// Retention is the purge loop of a context's Inbox.
	Retention
	// Background is a context's own background work, such as a periodic
	// sweep or an observer of the cluster, which may dispatch events or wake
	// handlers, so it starts after the Relays and purge loops.
	Background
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

// Until adapts run, which serves until its ctx ends, into a Runtime:
// Shutdown ends that ctx and waits for run to return. A run that returns
// before Shutdown stops the process, as any Runner's does.
func Until(name string, stage Stage, run func(context.Context) error) Runtime {
	return Runner(name, stage, &until{run: run, stop: make(chan struct{}), done: make(chan struct{})})
}

// Every adapts tick into a Runtime that calls it once every interval until
// Shutdown; a tick's own failure is its to report.
func Every(name string, stage Stage, interval time.Duration, tick func(context.Context)) Runtime {
	return Until(name, stage, func(ctx context.Context) error {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				tick(ctx)
			}
		}
	})
}

type until struct {
	run  func(context.Context) error
	mu   sync.Mutex
	ran  bool
	once sync.Once
	stop chan struct{}
	done chan struct{}
}

func (u *until) Run(ctx context.Context) error {
	u.mu.Lock()
	select {
	case <-u.stop:
		u.mu.Unlock()
		return nil
	default:
	}
	u.ran = true
	u.mu.Unlock()
	defer close(u.done)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-u.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return u.run(ctx)
}

func (u *until) Shutdown(ctx context.Context) error {
	u.mu.Lock()
	u.once.Do(func() { close(u.stop) })
	ran := u.ran
	u.mu.Unlock()
	if !ran {
		return nil
	}
	select {
	case <-u.done:
		return nil
	case <-ctx.Done():
		return oops.Wrap(ctx.Err())
	}
}
