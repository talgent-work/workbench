package runtimes_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jimu/components/lifecycle"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// A periodic runtime ticks until Shutdown, which waits for its tick to end.
func TestEveryTicksUntilShutdown(t *testing.T) {
	var ticks atomic.Int32
	runtime := runtimes.Every("computer.presence-sweep", runtimes.Background, time.Millisecond, func(context.Context) { ticks.Add(1) })
	require.NoError(t, runtime.Service.Start(context.Background()))
	require.Eventually(t, func() bool { return ticks.Load() >= 3 }, time.Second, time.Millisecond)
	require.NoError(t, runtime.Service.Shutdown(context.Background()))
	stopped := ticks.Load()
	time.Sleep(10 * time.Millisecond)
	require.Equal(t, stopped, ticks.Load(), "nothing ticks after Shutdown")
	require.NoError(t, runtime.Service.(lifecycle.Exiter).ExitErr())
}

// A run that ends before Shutdown reports its exit, which stops the process.
func TestARunEndingOnItsOwnReportsItsExit(t *testing.T) {
	failure := errors.New("watch refused")
	runtime := runtimes.Until("agent.sandbox-observer", runtimes.Background, func(context.Context) error { return failure })
	require.NoError(t, runtime.Service.Start(context.Background()))
	exiter := runtime.Service.(lifecycle.Exiter)
	select {
	case <-exiter.Exited():
	case <-time.After(time.Second):
		t.Fatal("the runtime did not report its exit")
	}
	require.ErrorIs(t, exiter.ExitErr(), failure)
}

// Shutdown ends the run's ctx and waits for it.
func TestUntilShutdownEndsTheRun(t *testing.T) {
	running, ended := make(chan struct{}), make(chan struct{})
	runtime := runtimes.Until("agent.sandbox-observer", runtimes.Background, func(ctx context.Context) error {
		close(running)
		<-ctx.Done()
		close(ended)
		return nil
	})
	require.NoError(t, runtime.Service.Start(context.Background()))
	<-running
	require.NoError(t, runtime.Service.Shutdown(context.Background()))
	select {
	case <-ended:
	default:
		t.Fatal("Shutdown returned before the run ended")
	}
}

// Background work starts after the Relays and purge loops.
func TestBackgroundWorkStartsAfterRelaysAndPurgeLoops(t *testing.T) {
	ordered := runtimes.Ordered([]runtimes.Runtime{
		{Name: "agent.sandbox-observer", Stage: runtimes.Background},
		{Name: "agent.inbox", Stage: runtimes.Retention},
		{Name: "agent.outbox", Stage: runtimes.Relay},
	})
	var names []string
	for _, runtime := range ordered {
		names = append(names, runtime.Name)
	}
	require.Equal(t, []string{"agent.outbox", "agent.inbox", "agent.sandbox-observer"}, names)
}
