// Package application holds Computer's use cases: Clouds, admission of runs
// and the Desks they hold.
package application

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/transaction"
	"github.com/samber/oops"

	"github.com/talgent-work/workbench/internal/business/computer/domain"
)

// CloudCapacity supplies this cluster's Cloud Capacity as its execution quota
// gives it now: the platform sets a Cloud's Capacity there, and the Cloud's
// Desks reserve within it.
type CloudCapacity interface {
	Capacity(ctx context.Context) (domain.Room, error)
}

// Queries reads Computers and Desks for listing.
type Queries interface {
	ListUsableComputers(ctx context.Context, personID string) ([]UsableComputer, error)
	ListOpenDesks(ctx context.Context, openedBefore time.Time, afterDeskID string, limit int) ([]OpenDesk, error)
	// ListManagedComputers lists a person's Managed Computers that are not
	// removed, newest first.
	ListManagedComputers(ctx context.Context, ownerID string) ([]ManagedComputer, error)
	// GetManagedComputer reads one of a person's Managed Computers, or fails
	// with domain.ErrComputerNotFound.
	GetManagedComputer(ctx context.Context, ownerID, computerID string) (ManagedComputer, error)
	// ListManagedPresence pages through active Managed Computers in identity
	// order, after a Computer identity, with whether each is reachable.
	ListManagedPresence(ctx context.Context, afterID string, limit int) ([]ManagedPresence, error)
}

// Application is Computer's use-case entry.
type Application struct {
	computers     domain.ComputerRepository
	desks         domain.DeskRepository
	transactions  transaction.Transactor
	capacity      CloudCapacity
	queries       Queries
	registrations Registrations
	connections   Connections
	cloud         Cloud
	minimum       string
	events        event.Dispatcher
	now           func() time.Time
	logger        *slog.Logger
}

// Dependencies groups what Computer's use cases consume.
type Dependencies struct {
	Computers     domain.ComputerRepository
	Desks         domain.DeskRepository
	Transactions  transaction.Transactor
	CloudCapacity CloudCapacity
	Queries       Queries
	// Registrations holds registrations until they are approved and redeemed.
	Registrations Registrations
	// Connections tells which Managed Computers the Computer Gateway holds.
	Connections Connections
	// Cloud is this cluster's Cloud as the platform sets it.
	Cloud Cloud
	// MinimumVersion is the oldest Talgent Computer release a Managed
	// Computer may take a run on; empty admits every release.
	MinimumVersion string
	// Events is Computer's Outbox: each use case dispatches the events its
	// Computers and Desks recorded in the transaction that saves them, and
	// its publications publish them once that commits.
	Events event.Dispatcher
	Now    func() time.Time
	Logger *slog.Logger
}

func NewApplication(deps Dependencies) *Application {
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Application{events: deps.Events, logger: logger, computers: deps.Computers, desks: deps.Desks, transactions: deps.Transactions, capacity: deps.CloudCapacity, queries: deps.Queries, registrations: deps.Registrations, connections: deps.Connections, cloud: deps.Cloud, minimum: deps.MinimumVersion, now: now}
}

// attempts bounds retries of a change that lost a concurrent update of the
// same Computer, or whose transaction the database rolled back on a lock
// conflict.
const attempts = 8

func retryConcurrent(ctx context.Context, fn func() error) error {
	var err error
	for range attempts {
		if err = fn(); !errors.Is(err, domain.ErrConcurrentModification) && !errors.Is(err, transaction.ErrConflict) {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return oops.Wrap(ctxErr)
		}
	}
	return err
}

// recorded drains the events the Computers and Desks a use case changed
// recorded, in the order they were recorded.
func recorded(computers []*domain.Computer, desks []*domain.Desk) []domain.Event {
	var events []domain.Event
	for _, computer := range computers {
		if computer != nil && computer.Events != nil {
			events = append(events, computer.Events.Drain()...)
		}
	}
	for _, desk := range desks {
		if desk != nil && desk.Events != nil {
			events = append(events, desk.Events.Drain()...)
		}
	}
	return events
}

// saveComputer saves one Computer and dispatches the events it recorded in
// one transaction, so the change and the records of its events commit or
// roll back together; a dispatch error rolls the change back.
func (a *Application) saveComputer(ctx context.Context, computer *domain.Computer) error {
	return a.transactions.Within(ctx, func(ctx context.Context) error {
		if err := a.computers.Save(ctx, computer); err != nil {
			return err
		}
		return a.events.DispatchAll(ctx, recorded([]*domain.Computer{computer}, nil))
	})
}

// MinimumVersion is the oldest Talgent Computer release a Managed Computer
// may take a run on, which its machine is told on each connection; empty
// admits every release.
func (a *Application) MinimumVersion() string { return a.minimum }
