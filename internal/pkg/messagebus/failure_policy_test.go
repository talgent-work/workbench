package messagebus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/go-jimu/components/message"
	jimukafka "github.com/go-jimu/contrib/message/kafka"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func failed(t *testing.T, stage jimukafka.Stage, err error, attempt int) jimukafka.Error {
	t.Helper()
	msg, merr := message.New(message.KindOf(&timestamppb.Timestamp{}), &timestamppb.Timestamp{Seconds: 42}, message.WithKey("work-1"))
	require.NoError(t, merr)
	return jimukafka.Error{Stage: stage, Record: &kgo.Record{Topic: "google.protobuf.Timestamp", Partition: 2, Offset: 7, Key: []byte("work-1"), Value: []byte("secret payload")},
		Message: msg, Err: err, Attempt: attempt}
}

// undecoded is a record that failed to decode: no message, only its headers.
func undecoded(t *testing.T, err error) jimukafka.Error {
	t.Helper()
	decoded := failed(t, jimukafka.StageDecode, err, 1)
	record := decoded.Record
	record.Headers = []kgo.RecordHeader{{Key: "jimu-message-kind", Value: []byte(decoded.Message.Kind())}, {Key: "jimu-message-id", Value: []byte(decoded.Message.ID())}}
	return jimukafka.Error{Stage: jimukafka.StageDecode, Record: record, Err: err, Attempt: 1}
}

// A transient failure is handled again however often it failed, so a
// dependency that is down holds its partition back instead of losing it.
func TestATransientFailureIsRetriedWithoutLimit(t *testing.T) {
	var logs bytes.Buffer
	policy := failurePolicy(slog.New(slog.NewJSONHandler(&logs, nil)))
	for _, err := range []error{errors.New("database unavailable"), jimukafka.ErrHandlerTimeout, &jimukafka.PanicError{Value: "boom"}} {
		for _, attempt := range []int{1, 3, 100, 10_000} {
			require.Equal(t, jimukafka.FailureActionRetry, policy.Decide(context.Background(), failed(t, jimukafka.StageHandle, err, attempt)), "%v at attempt %d", err, attempt)
		}
	}
	require.Empty(t, logs.String(), "nothing is dropped")
}

// A failure no retry can change is dropped at once and logged at Error with
// what names the message, never its payload.
func TestAFailureNoRetryChangesIsDroppedAndLogged(t *testing.T) {
	for name, failure := range map[string]jimukafka.Error{
		"permanent": failed(t, jimukafka.StageHandle, fmt.Errorf("%w: names no Work", message.ErrPermanent), 1),
		"decode":    undecoded(t, errors.New("cannot parse invalid wire-format data")),
		"unhandled": failed(t, jimukafka.StageUnhandled, message.ErrUnhandledKind, 1),
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			policy := failurePolicy(slog.New(slog.NewJSONHandler(&logs, nil)))
			require.Equal(t, jimukafka.FailureActionDrop, policy.Decide(context.Background(), failure))

			var entry map[string]any
			require.NoError(t, json.Unmarshal(logs.Bytes(), &entry))
			require.Equal(t, "ERROR", entry["level"])
			require.Equal(t, "messagebus message dropped", entry["msg"])
			require.Equal(t, "google.protobuf.Timestamp", entry["message_kind"])
			id := failure.Message.ID()
			if id == "" {
				id = string(failure.Record.Headers[1].Value)
			}
			require.NotEmpty(t, id)
			require.Equal(t, id, entry["message_id"])
			require.Equal(t, "work-1", entry["message_key"])
			require.Equal(t, string(failure.Stage), entry["stage"])
			require.Contains(t, logs.String(), failure.Err.Error())
			require.NotContains(t, logs.String(), "secret payload")
		})
	}
}
