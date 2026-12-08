package messagebus

import (
	"context"
	"log/slog"

	"github.com/go-jimu/components/logging"
	jimukafka "github.com/go-jimu/contrib/message/kafka"
	"github.com/twmb/franz-go/pkg/kgo"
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
		kind, id := string(failure.Message.Kind()), failure.Message.ID()
		if kind == "" && failure.Record != nil {
			// A record that did not decode carries its kind and ID in its
			// headers.
			kind, id = header(failure.Record, headerNames.MessageKind), header(failure.Record, headerNames.MessageID)
		}
		attrs = append(attrs, slog.String("message_kind", kind), slog.String("message_id", id))
		logger.LogAttrs(ctx, slog.LevelError, "messagebus message dropped", append(attrs, logging.Error(failure.Err))...)
		return jimukafka.FailureActionDrop
	})
}

// headerNames are the record headers that carry a message's metadata, the
// adapter's own names, set on the publisher and every consumer so the
// failure policy reads the headers they write.
var headerNames = jimukafka.HeaderNames{
	MessageID:   "jimu-message-id",
	MessageKind: "jimu-message-kind",
	OccurredAt:  "jimu-message-occurred-at",
}

func header(record *kgo.Record, key string) string {
	for _, h := range record.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}
