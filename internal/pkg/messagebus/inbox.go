package messagebus

import (
	"log/slog"

	"github.com/go-jimu/components/message/inbox"
	"github.com/go-jimu/components/transaction"
	inboxxorm "github.com/go-jimu/contrib/message/inbox/xorm"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/samber/oops"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// InboxOption is how long every context's Inbox keeps the keys of the
// messages it applied, and how often it purges older ones; a zero field
// takes the inbox package's default.
type InboxOption struct {
	// Retention must outlast the longest redelivery: a message redelivered
	// after its key was purged is applied again.
	Retention     database.Duration `json:"retention" toml:"retention" yaml:"retention"`
	PurgeInterval database.Duration `json:"purge-interval" toml:"purge-interval" yaml:"purge-interval"`
}

// Validate refuses negative settings.
func (o InboxOption) Validate() error {
	if o.Retention < 0 || o.PurgeInterval < 0 {
		return oops.New("messagebus: inbox settings must not be negative")
	}
	return nil
}

// InboxTable is the table of a context's Inbox records in its database.
func InboxTable(name string) string { return name + "_inbox_records" }

type inboxIn struct {
	fx.In
	Option     InboxOption `optional:"true"`
	DB         *jimuxorm.DB
	Transactor transaction.Transactor
	Logger     *slog.Logger
}

// Inbox provides, inside the module of the bounded context named name, that
// context's Inbox on the one database the module binds, private to the
// module, and runs its purge loop in pkg.Lifecycle. A Message Handler whose
// effect is in that database applies a message in one transaction with the
// Inbox record of its consumer name and the message ID, so a redelivery
// changes nothing.
func Inbox(name string) fx.Option {
	component := name + ".inbox"
	return fx.Options(
		fx.Provide(fx.Private, func(in inboxIn) (*inbox.Inbox, error) {
			if err := in.Option.Validate(); err != nil {
				return nil, err
			}
			store, err := inboxxorm.New(in.DB, inboxxorm.WithTable(InboxTable(name)))
			if err != nil {
				return nil, err
			}
			options := []inbox.Option{inbox.WithLogger(in.Logger.With(slog.String("component", component)))}
			if in.Option.Retention > 0 {
				options = append(options, inbox.WithRetention(in.Option.Retention.Duration()))
			}
			if in.Option.PurgeInterval > 0 {
				options = append(options, inbox.WithPurgeInterval(in.Option.PurgeInterval.Duration()))
			}
			return inbox.New(store, in.Transactor, options...)
		}),
		fx.Provide(fx.Annotate(func(ib *inbox.Inbox) runtimes.Runtime {
			return runtimes.Runner(component, runtimes.Retention, ib)
		}, fx.ResultTags(runtimes.Tag))),
	)
}
