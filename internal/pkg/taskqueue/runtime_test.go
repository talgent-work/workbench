package taskqueue

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/go-jimu/components/observe"
	componenttask "github.com/go-jimu/components/task"
	taskasynq "github.com/go-jimu/contrib/task/asynq"
	"github.com/gogo/protobuf/proto"
	"github.com/hibiken/asynq"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type runtimeTestPayload struct {
	ID string `json:"id"`
}

// servingLane is a lane serving handlers.
func servingLane(name string, option Option, logger *slog.Logger, handlers ...componenttask.Handler) (*Lane, error) {
	lane, err := NewLane(name, option, logger, nil, nil)
	if err != nil {
		return nil, err
	}
	for _, handler := range handlers {
		if err := lane.Register(handler); err != nil {
			return nil, err
		}
	}
	return lane, nil
}

// A lane is the registrar its context binds handlers to: it serves each kind
// once, and refuses a second handler of one kind and any handler bound once
// it runs.
func TestALaneServesEachBoundKindOnce(t *testing.T) {
	handler := componenttask.NewRawHandler("taskqueue.runtime.worker.v1", func(context.Context, componenttask.Task) error {
		return nil
	})
	lane, err := servingLane("runtime-test", Option{RedisAddr: "127.0.0.1:6379", QueueName: "runtime-test", WorkerConcurrency: 1},
		slog.New(slog.NewTextHandler(io.Discard, nil)), handler)
	if err != nil {
		t.Fatalf("new lane: %v", err)
	}
	if lane.Name() != "runtime-test" {
		t.Fatalf("lane name = %q", lane.Name())
	}
	if got := lane.Kinds(); !slices.Equal(got, []componenttask.Kind{"taskqueue.runtime.worker.v1"}) {
		t.Fatalf("kinds = %v", got)
	}
	if err := lane.Register(handler); err == nil {
		t.Fatal("a lane accepted two handlers of one task type")
	}
	lane.started = true
	other := componenttask.NewRawHandler("taskqueue.runtime.late.v1", func(context.Context, componenttask.Task) error { return nil })
	if err := lane.Register(other); !errors.Is(err, ErrLaneStarted) {
		t.Fatalf("late registration = %v, want ErrLaneStarted", err)
	}
}

// Each bound handler runs inside the lane's chain: it continues the trace its
// task carries, its failure on the last attempt is logged as an error, and a
// panic becomes a failure that is logged too.
func TestABoundHandlerContinuesItsTraceAndIsLogged(t *testing.T) {
	var logs bytes.Buffer
	type traceKey struct{}
	propagator := observe.NewPropagator(
		func(ctx context.Context, carrier observe.Carrier) {
			if trace, ok := ctx.Value(traceKey{}).(string); ok {
				carrier.Set("trace", trace)
			}
		},
		func(ctx context.Context, carrier observe.Carrier) context.Context {
			return context.WithValue(ctx, traceKey{}, carrier.Get("trace"))
		},
	)
	lane, err := NewLane("chain-test", Option{RedisAddr: "127.0.0.1:6379"}, slog.New(slog.NewJSONHandler(&logs, nil)), propagator, nil)
	if err != nil {
		t.Fatal(err)
	}
	var traced string
	if err := lane.Register(componenttask.NewRawHandler("taskqueue.chain.fail.v1", func(ctx context.Context, _ componenttask.Task) error {
		traced, _ = ctx.Value(traceKey{}).(string)
		return errors.New("refused")
	})); err != nil {
		t.Fatal(err)
	}
	if err := lane.Register(componenttask.NewRawHandler("taskqueue.chain.panic.v1", func(context.Context, componenttask.Task) error {
		panic("broken")
	})); err != nil {
		t.Fatal(err)
	}

	enqueued := &capturingEnqueuer{}
	traceCtx := context.WithValue(context.Background(), traceKey{}, "trace-1")
	failing, _ := componenttask.New(componenttask.Definition{Kind: "taskqueue.chain.fail.v1"}, nil, componenttask.WithID("object-1"))
	if err := componenttask.PropagatingEnqueuer(enqueued, propagator).Enqueue(traceCtx, failing); err != nil {
		t.Fatal(err)
	}
	last := componenttask.ContextWithExecutionInfo(context.Background(), componenttask.NewExecutionInfo(
		componenttask.WithExecutionTaskID("object-1"), componenttask.WithExecutionRetryCount(3), componenttask.WithExecutionMaxRetry(3)))
	if err := lane.worker.ProcessTask(last, asynqTask(t, enqueued.task)); err == nil {
		t.Fatal("a failed handler succeeded")
	}
	if traced != "trace-1" {
		t.Fatalf("handler saw trace %q, want the enqueue's", traced)
	}
	panicking, _ := componenttask.New(componenttask.Definition{Kind: "taskqueue.chain.panic.v1"}, nil)
	if err := lane.worker.ProcessTask(context.Background(), asynqTask(t, panicking)); !errors.Is(err, componenttask.ErrPanic) {
		t.Fatalf("panic = %v, want ErrPanic", err)
	}
	if got := strings.Count(logs.String(), `"level":"ERROR","msg":"task handler failed"`); got != 2 {
		t.Fatalf("logged %d failures as errors, want the last attempt's and the panic's:\n%s", got, logs.String())
	}
	if !strings.Contains(logs.String(), `"task_id":"object-1"`) {
		t.Fatalf("the failure does not name its task:\n%s", logs.String())
	}
}

type capturingEnqueuer struct{ task componenttask.Task }

func (c *capturingEnqueuer) Enqueue(_ context.Context, task componenttask.Task, _ ...componenttask.EnqueueOption) error {
	c.task = task
	return nil
}

func TestWorkerQueues_UsesMultipleConfiguredQueues(t *testing.T) {
	queues := workerQueues(Option{
		QueueName:  "legacy",
		QueueNames: []string{"scm-maintenance", " preview-convert ", ""},
	})
	if len(queues) != 2 || queues["scm-maintenance"] != 1 || queues["preview-convert"] != 1 {
		t.Fatalf("queues = %#v, want scm-maintenance and preview-convert", queues)
	}
}

func TestWorkerQueues_FallsBackToSingleQueueName(t *testing.T) {
	queues := workerQueues(Option{QueueName: "supervisor"})
	if len(queues) != 1 || queues["supervisor"] != 1 {
		t.Fatalf("queues = %#v, want supervisor", queues)
	}
}

// asynqTask is task as the worker receives it from Redis.
func asynqTask(t *testing.T, task componenttask.Task) *asynq.Task {
	t.Helper()
	headers := task.Headers()
	if headers == nil {
		headers = map[string]string{}
	}
	if codec := task.PayloadCodec(); codec != "" {
		headers[taskasynq.PayloadCodecHeader] = codec
	}
	return asynq.NewTaskWithHeaders(string(task.Kind()), task.Payload(), headers)
}

// A task queued before tasks recorded their payload codec carries protobuf,
// and its typed handler still reads it; a task that records its codec is
// read with it.
func TestATaskRecordingNoCodecIsReadAsProtobuf(t *testing.T) {
	lane, err := NewLane("codec-test", Option{RedisAddr: "127.0.0.1:6379"}, slog.New(slog.DiscardHandler), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var read []string
	def := componenttask.Definition{Kind: "taskqueue.codec.v1"}
	if err := componenttask.Bind(componenttask.NewSchemaRegistry(), lane, def, func(_ context.Context, _ componenttask.Task, payload *wrapperspb.StringValue) error {
		read = append(read, payload.GetValue())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := proto.Marshal(wrapperspb.String("queued earlier"))
	if err != nil {
		t.Fatal(err)
	}
	earlier, _ := componenttask.New(def, raw)
	current, _ := componenttask.NewJSON(def, wrapperspb.String("queued now"))
	for _, queued := range []componenttask.Task{earlier, current} {
		if err := lane.worker.ProcessTask(context.Background(), asynqTask(t, queued)); err != nil {
			t.Fatalf("%s: %v", queued.PayloadCodec(), err)
		}
	}
	if !slices.Equal(read, []string{"queued earlier", "queued now"}) {
		t.Fatalf("read %v", read)
	}
}
