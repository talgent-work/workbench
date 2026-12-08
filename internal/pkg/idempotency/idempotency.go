// Package idempotency builds each bounded context's idempotency Guard: the
// record, in the context's own database, of every command that carried an
// idempotency key, so a repeat of the key replays the first result instead
// of running the command again. pkg.Lifecycle runs each Guard's purge loop.
package idempotency

import (
	"errors"
	"log/slog"
	"os"

	jimuidempotency "github.com/go-jimu/components/idempotency"
	"github.com/go-jimu/components/transaction"
	idemxorm "github.com/go-jimu/contrib/idempotency/xorm"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// Option is how every context's Guard keeps its records; a zero field takes
// the idempotency package's default.
type Option struct {
	// Owner names this process in record leases, at most 191 bytes; empty
	// means the hostname, the pod name in Kubernetes.
	Owner string `json:"owner" toml:"owner" yaml:"owner"`
	// Lease bounds one run of a command; a repeat of its key is refused as
	// in progress until then.
	Lease database.Duration `json:"lease" toml:"lease" yaml:"lease"`
	// TTL is how long a key replays its first result.
	TTL           database.Duration `json:"ttl" toml:"ttl" yaml:"ttl"`
	PurgeInterval database.Duration `json:"purge-interval" toml:"purge-interval" yaml:"purge-interval"`
}

// maxOwnerLength is the width of the records' owner column.
const maxOwnerLength = 191

// Validate refuses negative settings and an owner the records cannot hold.
func (o Option) Validate() error {
	if len(o.Owner) > maxOwnerLength {
		return errors.New("idempotency: owner is longer than 191 bytes")
	}
	if o.Lease < 0 || o.TTL < 0 || o.PurgeInterval < 0 {
		return errors.New("idempotency: settings must not be negative")
	}
	return nil
}

// Table is the table of a context's idempotency records in its database.
func Table(name string) string { return name + "_idempotency_records" }

type guardIn struct {
	fx.In
	Option     Option `optional:"true"`
	DB         *jimuxorm.DB
	Transactor transaction.Transactor
	Logger     *slog.Logger
}

// Guard provides, inside the module of the bounded context named name, that
// context's Guard on the one database the module binds, private to the
// module, and runs its purge loop in pkg.Lifecycle. A command's writes run in
// idempotency.DoWithin on it, so its record commits with them.
func Guard(name string) fx.Option {
	component := name + ".idempotency"
	return fx.Options(
		fx.Provide(fx.Private, func(in guardIn) (*jimuidempotency.Guard, error) {
			if err := in.Option.Validate(); err != nil {
				return nil, err
			}
			store, err := idemxorm.New(in.DB, idemxorm.WithTable(Table(name)))
			if err != nil {
				return nil, err
			}
			owner := in.Option.Owner
			if owner == "" {
				owner, _ = os.Hostname()
			}
			options := []jimuidempotency.Option{
				jimuidempotency.WithTransactor(in.Transactor),
				jimuidempotency.WithLogger(in.Logger.With(slog.String("component", component))),
			}
			if owner != "" {
				options = append(options, jimuidempotency.WithOwner(owner))
			}
			if in.Option.Lease > 0 {
				options = append(options, jimuidempotency.WithLease(in.Option.Lease.Duration()))
			}
			if in.Option.TTL > 0 {
				options = append(options, jimuidempotency.WithTTL(in.Option.TTL.Duration()))
			}
			if in.Option.PurgeInterval > 0 {
				options = append(options, jimuidempotency.WithPurgeInterval(in.Option.PurgeInterval.Duration()))
			}
			return jimuidempotency.New(store, options...)
		}),
		fx.Provide(fx.Annotate(func(guard *jimuidempotency.Guard) runtimes.Runtime {
			return runtimes.Runner(component, runtimes.Retention, guard)
		}, fx.ResultTags(runtimes.Tag))),
	)
}
