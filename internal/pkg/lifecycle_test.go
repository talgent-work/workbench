package pkg

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/pkg/messagebus"
	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// The Group starts every context's dispatchers, then their Relays, then the
// purge loops, and only then the consumers, whatever order the modules
// provided them in; it shuts them down in reverse, so the events the
// consumers raised are drained after they stopped.
func TestTheGroupStartsRuntimesByStageBeforeTheEntryPoints(t *testing.T) {
	var journal journal
	in := processRuntimes{
		Runtimes: []runtimes.Runtime{
			{Name: "storage.idempotency", Stage: runtimes.Retention, Service: journal.service("storage.idempotency")},
			{Name: "agent.outbox", Stage: runtimes.Relay, Service: journal.service("agent.outbox")},
			{Name: "marketplace.eventbus", Stage: runtimes.Dispatcher, Service: journal.service("marketplace.eventbus")},
			{Name: "agent.eventbus", Stage: runtimes.Dispatcher, Service: journal.service("agent.eventbus")},
			{Name: "account.outbox", Stage: runtimes.Relay, Service: journal.service("account.outbox")},
		},
		Consumers:  []*messagebus.Consumer{{Group: "agent-desk-assignments", Service: journal.service("consumer")}},
		Shutdowner: &shutdowns{},
		Logger:     slog.New(slog.DiscardHandler),
	}
	group, err := newGroup(in)
	require.NoError(t, err)

	require.NoError(t, group.Start(context.Background()))
	require.NoError(t, group.Shutdown(context.Background()))

	require.Equal(t, []string{
		"start agent.eventbus", "start marketplace.eventbus",
		"start account.outbox", "start agent.outbox",
		"start storage.idempotency",
		"start consumer",
		"stop consumer",
		"stop storage.idempotency",
		"stop agent.outbox", "stop account.outbox",
		"stop marketplace.eventbus", "stop agent.eventbus",
	}, journal.entries())
}

// A runtime that stops serving on its own, such as a Relay whose database
// went away or a consumer after a failed commit, shuts the process down with
// a failure exit code, so it restarts and picks its work up again.
func TestARuntimeStoppingOnItsOwnShutsTheProcessDown(t *testing.T) {
	stopped := make(chan struct{})
	shutdowner := &shutdowns{}
	in := processRuntimes{
		Runtimes:   []runtimes.Runtime{runtimes.Runner("agent.outbox", runtimes.Relay, failing{stopped: stopped})},
		Shutdowner: shutdowner,
		Logger:     slog.New(slog.DiscardHandler),
	}
	group, err := newGroup(in)
	require.NoError(t, err)
	require.NoError(t, group.Start(context.Background()))

	close(stopped)
	require.Eventually(t, shutdowner.failedExit, time.Second, 10*time.Millisecond)
	require.NoError(t, group.Shutdown(context.Background()))
}

type journal struct {
	mu   sync.Mutex
	logs []string
}

func (j *journal) record(entry string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.logs = append(j.logs, entry)
}

func (j *journal) entries() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.logs...)
}

func (j *journal) service(name string) phase {
	return phase{
		start:    func(context.Context) error { j.record("start " + name); return nil },
		shutdown: func(context.Context) error { j.record("stop " + name); return nil },
	}
}

// failing is a Runner whose Run ends on its own once stopped is closed.
type failing struct{ stopped chan struct{} }

func (f failing) Run(ctx context.Context) error {
	select {
	case <-f.stopped:
		return errors.New("database went away")
	case <-ctx.Done():
		return nil
	}
}

func (failing) Shutdown(context.Context) error { return nil }

// shutdowns records the shutdowns a runtime requested.
type shutdowns struct {
	mu       sync.Mutex
	requests [][]fx.ShutdownOption
}

func (s *shutdowns) Shutdown(options ...fx.ShutdownOption) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, options)
	return nil
}

// failedExit reports whether exactly one shutdown was requested, with the
// failure exit code.
func (s *shutdowns) failedExit() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests) == 1 && len(s.requests[0]) == 1 && s.requests[0][0] == fx.ExitCode(fatalExitCode)
}
