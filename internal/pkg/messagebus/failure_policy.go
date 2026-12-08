package messagebus

import (
	"context"
	"log/slog"

	"github.com/go-jimu/components/logging"
	jimukafka "github.com/go-jimu/contrib/message/kafka"
)

// failurePolicy decides each failed message of a consumer. A failure that a
// retry may heal, as jimukafka.DefaultRetryable judges it (a handler error,
// timeout or panic not marked message.ErrPermanent), is handled again in
// place with no attempt limit, after consumerRetryBackoff: its partition
// waits, and nothing is lost while a dependency is down. A failure no retry
// can change (a payload that does not decode, a kind no handler is bound to,
// or a handler error marked message.ErrPermanent) is dropped at once and
// logged at Error with the message's kind, ID and key and the error, never
// its payload.
func failurePolicy(logger *slog.Logger) jimukafka.FailurePolicy {
	return jimukafka.FailurePolicyFunc(func(ctx context.Context, failure jimukafka.Error) jimukafka.FailureAction {
		if jimukafka.DefaultRetryable(failure) {
			return jimukafka.FailureActionRetry
		}
		attrs := []slog.Attr{slog.String("stage", string(failure.Stage))}
		if record := failure.Record; record != nil {
			attrs = append(attrs,
				slog.String("kafka_topic", record.Topic),
				slog.Int("kafka_partition", int(record.Partition)),
				slog.Int64("kafka_offset", record.Offset),
				slog.String("message_key", string(record.Key)))
		}
		if kind := failure.Message.Kind(); kind != "" {
			attrs = append(attrs, slog.String("message_kind", string(kind)), slog.String("message_id", failure.Message.ID()))
		}
		logger.LogAttrs(ctx, slog.LevelError, "messagebus message dropped", append(attrs, logging.Error(failure.Err))...)
		return jimukafka.FailureActionDrop
	})
}
