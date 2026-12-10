package eventbus

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/lifecycle"
	jimulogging "github.com/go-jimu/components/logging"
	"github.com/go-jimu/components/retry"
	outboxxorm "github.com/go-jimu/contrib/event/outbox/xorm"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/samber/oops"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// OutboxOption is the Relay policy every context's Outbox runs by; a zero
// field takes the outbox package's default.
type OutboxOption struct {
	// Owner names this process in record leases, at most 191 bytes; empty
	// means the hostname, the pod name in Kubernetes.
	Owner string `json:"owner" toml:"owner" yaml:"owner"`
	// Lease bounds one run of one record; size it above the slowest
	// must-run handler.
	Lease        database.Duration `json:"lease" toml:"lease" yaml:"lease"`
	PollInterval database.Duration `json:"poll-interval" toml:"poll-interval" yaml:"poll-interval"`
	Workers      int               `json:"workers" toml:"workers" yaml:"workers"`
	BatchSize    int               `json:"batch-size" toml:"batch-size" yaml:"batch-size"`
	// MinBackoff and MaxBackoff bound the exponential wait before a failed
	// record is run again; it is retried until it succeeds.
	MinBackoff database.Duration `json:"min-backoff" toml:"min-backoff" yaml:"min-backoff"`
	MaxBackoff database.Duration `json:"max-backoff" toml:"max-backoff" yaml:"max-backoff"`
	// Retention is how long done records stay before the Relay purges them.
	Retention database.Duration `json:"retention" toml:"retention" yaml:"retention"`
}

// maxOwnerLength is the width of the records' lease_owner column; a longer
// owner fails every insert.
const maxOwnerLength = 191

const (
	defaultMinBackoff = time.Second
	defaultMaxBackoff = 5 * time.Minute
)

// Validate refuses negative settings, an owner the records cannot hold and
// a backoff whose maximum is below its minimum.
func (o OutboxOption) Validate() error {
	if len(o.Owner) > maxOwnerLength {
		return oops.Errorf("eventbus: outbox owner is longer than %d bytes", maxOwnerLength)
	}
	if o.Lease < 0 || o.PollInterval < 0 || o.MinBackoff < 0 || o.MaxBackoff < 0 || o.Retention < 0 || o.Workers < 0 || o.BatchSize < 0 {
		return oops.New("eventbus: outbox settings must not be negative")
	}
	if o.backoff().max < o.backoff().min {
		return oops.New("eventbus: outbox max-backoff must not be below min-backoff")
	}
	return nil
}

type backoffRange struct{ min, max time.Duration }

func (o OutboxOption) backoff() backoffRange {
	return backoffRange{min: orDefault(o.MinBackoff.Duration(), defaultMinBackoff), max: orDefault(o.MaxBackoff.Duration(), defaultMaxBackoff)}
}

func (o OutboxOption) options() []outbox.Option {
	owner := o.Owner
	if owner == "" {
		owner, _ = os.Hostname()
	}
	backoff := o.backoff()
	options := []outbox.Option{
		outbox.WithBackoff(retry.Exponential(retry.ExponentialConfig{Min: backoff.min, Max: backoff.max})),
	}
	if owner != "" {
		options = append(options, outbox.WithOwner(owner))
	}
	if o.Lease > 0 {
		options = append(options, outbox.WithLease(o.Lease.Duration()))
	}
	if o.PollInterval > 0 {
		options = append(options, outbox.WithPollInterval(o.PollInterval.Duration()))
	}
	if o.Workers > 0 {
		options = append(options, outbox.WithWorkers(o.Workers))
	}
	if o.BatchSize > 0 {
		options = append(options, outbox.WithBatchSize(o.BatchSize))
	}
	if o.Retention > 0 {
		options = append(options, outbox.WithRetention(o.Retention.Duration()))
	}
	return options
}

// OutboxTable is the table of a context's Outbox records in its database:
// contexts sharing a database never see each other's records, and a Relay
// claims only its own context's.
func OutboxTable(name string) string { return name + "_outbox_records" }

type outboxIn struct {
	fx.In
	Option OutboxOption `optional:"true"`
	DB     *jimuxorm.DB
	Logger *slog.Logger
}

// Outbox provides, inside the module of the bounded context named name,
// that context's Outbox on the one database the module binds, as the
// module's event.Dispatcher, and runs its Relay in pkg.Lifecycle. A use case
// saves its Aggregates and dispatches their drained events in one Within of
// that database, and returns the dispatch error, so a change and the records
// of its events commit or roll back together. The context binds every
// handler of its events, its publications included, to the *outbox.Outbox;
// both stay private to the module.
func Outbox(name string) fx.Option {
	component := name + ".outbox"
	return fx.Options(
		fx.Provide(fx.Private, func(in outboxIn) (*outbox.Outbox, error) {
			return NewOutbox(name, in.Option, in.DB, in.Logger)
		}),
		fx.Provide(fx.Private, func(ob *outbox.Outbox) event.Dispatcher { return ob }),
		fx.Provide(fx.Annotate(func(ob *outbox.Outbox, logger *slog.Logger) runtimes.Runtime {
			logger = logger.With(slog.String("component", component))
			// Run's ctx carries values only: Shutdown stops the Relay.
			return runtimes.Runner(component, runtimes.Relay, ob, lifecycle.WithRunContext(func() context.Context {
				return jimulogging.NewContext(context.Background(), logger)
			}))
		}, fx.ResultTags(runtimes.Tag))),
	)
}

// NewOutbox builds the Outbox of the bounded context named name on its
// database, as Outbox provides it.
func NewOutbox(name string, option OutboxOption, db *jimuxorm.DB, logger *slog.Logger) (*outbox.Outbox, error) {
	if err := option.Validate(); err != nil {
		return nil, err
	}
	store, err := outboxxorm.New(db, outboxxorm.WithTable(OutboxTable(name)))
	if err != nil {
		return nil, err
	}
	options := append(option.options(), outbox.WithLogger(logger.With(slog.String("component", name+".outbox"))))
	return outbox.New(store, outbox.NewRegistry(), options...)
}

func orDefault(value, fallback time.Duration) time.Duration {
	if value == 0 {
		return fallback
	}
	return value
}
