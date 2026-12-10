package messagebus

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jimu/components/lifecycle"
	"github.com/go-jimu/components/message"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/yaml.v3"
)

func TestOptionYAMLUnmarshal(t *testing.T) {
	var option Option
	require.NoError(t, yaml.Unmarshal([]byte("brokers:\n  - 127.0.0.1:9092\n"), &option))
	require.Equal(t, []string{"127.0.0.1:9092"}, option.Brokers)
	require.NoError(t, option.Validate())
	require.Error(t, Option{Brokers: []string{" "}}.Validate())
}

// Several handlers of one consumer may listen to the same fact; the consumer
// reads its topic once.
func TestTopicsNameEachKindOnce(t *testing.T) {
	require.Equal(t, []string{"a.v1.Fact", "b.v1.Fact"}, Topics{"a.v1.Fact", "", "b.v1.Fact", "a.v1.Fact"}.Strings())
}

// The adapter refuses at construction a client that commits on its own or
// rebalances while a batch is still being handled, and one without a payload
// resolver; NewConsumer builds one it accepts, binding its handlers' payloads
// into the shared registry.
func TestNewConsumerBindsItsHandlers(t *testing.T) {
	discard := slog.New(slog.DiscardHandler)
	payloads := message.NewPayloadRegistry()
	bind := func(s message.Subscriber) error {
		return message.Bind(payloads, s, func(context.Context, message.Message, *timestamppb.Timestamp) error { return nil })
	}
	consumer, err := NewConsumer(Option{Brokers: []string{"127.0.0.1:9092"}}, "group-a", payloads, discard, bind)
	require.NoError(t, err)
	require.Equal(t, "group-a", consumer.Group)
	require.Equal(t, []string{"google.protobuf.Timestamp"}, consumer.Topics)
	resolved, err := payloads.Resolve(message.KindOf(&timestamppb.Timestamp{}))
	require.NoError(t, err)
	require.IsType(t, &timestamppb.Timestamp{}, resolved)
	require.NoError(t, consumer.Shutdown(context.Background()), "a consumer shut down before it ran never runs")

	_, err = NewConsumer(Option{Brokers: []string{"127.0.0.1:9092"}}, " ", payloads, discard, bind)
	require.Error(t, err, "a consumer needs its own group")
	_, err = NewConsumer(Option{Brokers: []string{"127.0.0.1:9092"}}, "group-a", payloads, discard, func(message.Subscriber) error { return errors.New("not bound") })
	require.ErrorContains(t, err, "not bound")
}

// A consumer that stops on its own cannot go on: it reports its exit, so the
// process's lifecycle.Group shuts the process down, and its client leaves the
// group; the restart consumes again from the last commit.
func TestConsumerStoppingOnItsOwnReportsItsExit(t *testing.T) {
	runner := &fakeRunner{stop: make(chan error, 1)}
	consumer := newConsumer("group-a", runner, slog.New(slog.DiscardHandler))
	require.NoError(t, consumer.Start(context.Background()))

	runner.stop <- errors.New("commit failed")
	exiter, ok := consumer.Service.(lifecycle.Exiter)
	require.True(t, ok)
	select {
	case <-exiter.Exited():
	case <-time.After(time.Second):
		t.Fatal("the consumer did not report its exit")
	}
	require.ErrorContains(t, exiter.ExitErr(), "commit failed")
	require.True(t, runner.closed.Load(), "the client leaves its group")
	require.NoError(t, consumer.Shutdown(context.Background()))
}

// Shutdown drains the consumer gracefully, so running handlers finish instead
// of being canceled, and waits for its run to end.
func TestConsumerShutdownDrainsGracefully(t *testing.T) {
	runner := &fakeRunner{stop: make(chan error, 1)}
	consumer := newConsumer("group-a", runner, slog.New(slog.DiscardHandler))
	require.NoError(t, consumer.Start(context.Background()))

	require.NoError(t, consumer.Shutdown(context.Background()))
	require.True(t, runner.shutdown.Load())
	require.False(t, runner.canceled.Load(), "a graceful stop does not cancel the run")
	require.True(t, runner.closed.Load())
	exiter := consumer.Service.(lifecycle.Exiter)
	require.NoError(t, exiter.ExitErr())
}

type fakeRunner struct {
	stop     chan error
	shutdown atomic.Bool
	canceled atomic.Bool
	closed   atomic.Bool
}

func (r *fakeRunner) Run(ctx context.Context) error {
	select {
	case err := <-r.stop:
		return err
	case <-ctx.Done():
		r.canceled.Store(true)
		return nil
	}
}

func (r *fakeRunner) Shutdown(context.Context) error {
	r.shutdown.Store(true)
	r.stop <- nil
	return nil
}

func (r *fakeRunner) Close() { r.closed.Store(true) }
