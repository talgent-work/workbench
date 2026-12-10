// Package messagebus publishes and consumes Integration Messages on Kafka
// through the go-jimu Kafka adapter. Bounded contexts depend on
// message.Publisher, message.Subscriber and message.Bind only; brokers,
// consumer groups, topics, the failure policy and the consumers' lifecycle
// stay here.
//
// A process lists PublisherModule when it publishes, and ConsumerModule when
// it consumes. A module that consumes builds its own Consumer with
// NewConsumer, under its own consumer group so that its progress never
// depends on another module's, binding its Message Handlers with message.Bind
// on the process's shared payload registry, and provides the Consumer under
// ConsumerTag; pkg.Lifecycle runs every Consumer. A context whose handlers
// write its database also lists Inbox, so each message applies once.
package messagebus

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/go-jimu/components/message"
	"github.com/go-jimu/components/retry"
	jimukafka "github.com/go-jimu/contrib/message/kafka"
	"github.com/samber/oops"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/fx"
)

const (
	publisherAttempts = 3
	publisherBackoff  = 100 * time.Millisecond
	// handlerTimeout bounds one message's handlers. The consumer holds a
	// rebalance until its batch is committed, and the client gives up its
	// group session after kgo's 60s RebalanceTimeout; a stuck handler gives up
	// well within it, leaving room for the rest of its partition's batch.
	handlerTimeout = 20 * time.Second
	// clientLogLevel keeps franz-go's lifecycle logs, such as group joins,
	// partition assignments and broker connections, without logging every
	// request.
	clientLogLevel = kgo.LogLevelInfo
	// consumerFetchMaxWait bounds how long the broker holds a fetch that has
	// no records. A partition the consumer resumes after a retry backoff is
	// fetched only by the next fetch, so on an idle topic every retry waits at
	// least this long; kgo's 5s default would stretch the consumer's 1s and 2s
	// backoffs to 5s each.
	consumerFetchMaxWait = time.Second
)

// consumerRetryBackoff waits 1s, doubling up to a minute, before a failed
// message is handled again. It sets no jitter, unlike the adapter's default,
// which would spread each wait anywhere down to zero.
var consumerRetryBackoff = retry.Exponential(retry.ExponentialConfig{Min: time.Second, Max: time.Minute, Jitter: retry.JitterNone})

// consumerFailures decides each failed message of a consumer. A failure a
// retry may heal, as jimukafka.DefaultRetryable judges it (a handler error,
// timeout or panic not marked message.ErrPermanent), is handled again in
// place with no attempt limit, after consumerRetryBackoff: its partition
// waits, and nothing is lost while a dependency is down. A failure no retry
// can change (a payload that does not decode, a kind no handler is bound to,
// or a handler error marked message.ErrPermanent) is dropped at once; the
// adapter logs the drop at Error with the record's topic, partition and
// offset, the message's kind and ID once decoded, the stage and the error,
// never the payload.
var consumerFailures = jimukafka.RetryPolicy(jimukafka.RetryConfig{UnlimitedAttempts: true, OnExhausted: jimukafka.FailureActionDrop})

// Option locates the Kafka brokers.
type Option struct {
	Brokers []string `json:"brokers" toml:"brokers" yaml:"brokers"`
}

// Validate requires at least one broker.
func (o Option) Validate() error {
	for _, broker := range o.Brokers {
		if strings.TrimSpace(broker) != "" {
			return nil
		}
	}
	return oops.New("messagebus: at least one broker is required")
}

// ConsumerModule provides the process's payload registry, which every
// consumer resolves payloads with and every message.Bind fills.
var ConsumerModule = fx.Module("internal.pkg.messagebus.consumers",
	fx.Provide(message.NewPayloadRegistry),
)

// PublisherModule provides the process's message.Publisher.
var PublisherModule = fx.Module("internal.pkg.messagebus.publisher",
	fx.Provide(NewPublisher),
)

// NewPublisher publishes through one producer client, acknowledged by every
// in-sync replica. Publish is synchronous, so the client holds nothing to
// flush and stays open until the process exits.
func NewPublisher(option Option, logger *slog.Logger) (message.Publisher, error) {
	if err := option.Validate(); err != nil {
		return nil, err
	}
	client, err := jimukafka.NewClient(
		kgo.SeedBrokers(option.Brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerBatchCompression(kgo.SnappyCompression()),
		kgo.AllowAutoTopicCreation(),
		kgo.WithLogger(jimukafka.KgoLogger(logger, clientLogLevel)),
	)
	if err != nil {
		return nil, fmt.Errorf("messagebus publisher: %w", err)
	}
	return jimukafka.NewPublisher(client, jimukafka.WithPublishRetry(publisherAttempts, retry.BackoffFunc(func(attempt int) time.Duration {
		return time.Duration(max(attempt, 1)) * publisherBackoff
	}))), nil
}

// NewConsumer consumes, in group, the topics of the handlers bind subscribes,
// resolving payloads with payloads, the registry message.Bind fills. Failures
// follow consumerFailures: a transient one is handled again in place until it
// succeeds, and one no retry can change is dropped and logged.
func NewConsumer(option Option, group string, payloads *message.PayloadRegistry, logger *slog.Logger, bind func(message.Subscriber) error) (*Consumer, error) {
	if err := option.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(group) == "" {
		return nil, oops.New("messagebus: a consumer group is required")
	}
	if payloads == nil || bind == nil {
		return nil, oops.New("messagebus: a consumer needs the payload registry and its handlers")
	}
	handlers := &bound{}
	if err := bind(handlers); err != nil {
		return nil, fmt.Errorf("messagebus consumer %s: %w", group, err)
	}
	client, err := jimukafka.NewClient(
		kgo.SeedBrokers(option.Brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(handlers.topics().Strings()...),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.FetchMaxWait(consumerFetchMaxWait),
		kgo.AllowAutoTopicCreation(),
		kgo.WithLogger(jimukafka.KgoLogger(logger, clientLogLevel)),
	)
	if err != nil {
		return nil, fmt.Errorf("messagebus consumer %s: %w", group, err)
	}
	runner, err := jimukafka.NewConsumer(client,
		consumerFailures,
		jimukafka.WithRetryBackoff(consumerRetryBackoff),
		jimukafka.WithPayloadResolver(payloads),
		jimukafka.WithHandlerTimeout(handlerTimeout),
		jimukafka.WithLogger(logger),
		jimukafka.WithCloseClient(true),
	)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("messagebus consumer %s: %w", group, err)
	}
	for _, handler := range handlers.handlers {
		if err := runner.Subscribe(handler); err != nil {
			runner.Close()
			return nil, fmt.Errorf("messagebus consumer %s: %w", group, err)
		}
	}
	consumer := newConsumer(group, runner, logger.With(slog.String("consumer_group", group)))
	consumer.Topics = handlers.topics().Strings()
	return consumer, nil
}

// bound keeps the handlers a module binds, so the consumer reads their
// topics, before it subscribes them to the consumer it builds.
type bound struct{ handlers []message.Handler }

func (b *bound) Subscribe(handler message.Handler) error {
	if handler == nil {
		return oops.New("messagebus: a nil handler")
	}
	b.handlers = append(b.handlers, handler)
	return nil
}

func (b *bound) topics() Topics {
	var topics Topics
	for _, handler := range b.handlers {
		topics = append(topics, handler.Listening()...)
	}
	return topics
}

// Topics are the kinds of the facts a consumer reads; a kind's topic is the
// kind itself.
type Topics []message.Kind

// Strings names each topic once: several handlers of one consumer may listen
// to the same fact.
func (t Topics) Strings() []string {
	topics := make([]string, 0, len(t))
	seen := make(map[message.Kind]bool, len(t))
	for _, kind := range t {
		if kind == "" || seen[kind] {
			continue
		}
		seen[kind] = true
		topics = append(topics, string(kind))
	}
	return topics
}
