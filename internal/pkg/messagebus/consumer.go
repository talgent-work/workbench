package messagebus

import (
	"context"
	"log/slog"

	"github.com/go-jimu/components/lifecycle"
	"github.com/go-jimu/components/logging"
)

// ConsumerTag collects the process's consumers for pkg.Lifecycle; a module
// provides its Consumer under it.
const ConsumerTag = `group:"messagebus.consumers"`

// consumerRunner is the adapter's consumer: a run, its graceful shutdown and
// the client it closes once the run ended.
type consumerRunner interface {
	lifecycle.Runner
	Close()
}

// Consumer is one consumer group's run, an entry point pkg.Lifecycle runs in
// the process's lifecycle.Group. Its Start returns once a broker answered;
// its Shutdown lets running handlers finish and commit, and is forced once
// its ctx ends. A client serves a single run, so a run that stops on its own,
// such as after a failed commit, stops the process through the Group; its
// restart consumes again from the last commit.
type Consumer struct {
	// Group is the consumer group, which names the Consumer in the Group.
	Group string
	// Topics are the topics it consumes: the kinds its handlers are bound to.
	Topics []string
	lifecycle.Service
}

func newConsumer(group string, runner consumerRunner, logger *slog.Logger) *Consumer {
	// Run's ctx carries the handlers' logger only: Shutdown stops the run.
	return &Consumer{Group: group, Service: lifecycle.Adapt("messagebus."+group, closing{runner}, lifecycle.WithRunContext(func() context.Context {
		return logging.NewContext(context.Background(), logger)
	}))}
}

// closing closes the run's client once the run ended, leaving the consumer
// group at once so its partitions are reassigned without waiting for the
// session timeout. It keeps the runner's readiness.
type closing struct{ consumerRunner }

func (c closing) Run(ctx context.Context) error {
	defer c.Close()
	return c.consumerRunner.Run(ctx)
}

func (c closing) Ready() <-chan struct{} {
	if readier, ok := c.consumerRunner.(lifecycle.Readier); ok {
		return readier.Ready()
	}
	ready := make(chan struct{})
	close(ready)
	return ready
}
