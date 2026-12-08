package messagebus

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/go-jimu/components/message"
	jimukafka "github.com/go-jimu/contrib/message/kafka"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"
)

func failed(stage jimukafka.Stage, err error, attempt int) jimukafka.Error {
	return jimukafka.Error{Stage: stage, Record: &kgo.Record{Topic: "google.protobuf.Timestamp", Partition: 2, Offset: 7}, Err: err, Attempt: attempt}
}

// A transient failure is handled again however often it failed, so a
// dependency that is down holds its partition back instead of losing it.
func TestATransientFailureIsRetriedWithoutLimit(t *testing.T) {
	for _, err := range []error{errors.New("database unavailable"), jimukafka.ErrHandlerTimeout, &jimukafka.PanicError{Value: "boom"}} {
		for _, attempt := range []int{1, 3, 100, 10_000} {
			require.Equal(t, jimukafka.FailureActionRetry, consumerFailures.Decide(context.Background(), failed(jimukafka.StageHandle, err, attempt)), "%v at attempt %d", err, attempt)
		}
	}
}

// A failure no retry can change is dropped at once, for the adapter to log.
func TestAFailureNoRetryChangesIsDropped(t *testing.T) {
	for name, failure := range map[string]jimukafka.Error{
		"permanent": failed(jimukafka.StageHandle, fmt.Errorf("%w: names no Work", message.ErrPermanent), 1),
		"decode":    failed(jimukafka.StageDecode, errors.New("cannot parse invalid wire-format data"), 1),
		"unhandled": failed(jimukafka.StageUnhandled, message.ErrUnhandledKind, 1),
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, jimukafka.FailureActionDrop, consumerFailures.Decide(context.Background(), failure))
		})
	}
}
