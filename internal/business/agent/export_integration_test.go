//go:build integration

package agent

import (
	"log/slog"
	"time"

	domainevent "github.com/go-jimu/components/event"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// NewTransactions is Agent's command.Transactions on db, for tests of what a
// use case commits.
func NewTransactions(db *jimuxorm.DB, events domainevent.Dispatcher) command.Transactions {
	return newTransactions(db, events)
}

// NewCommittedWorks is Agent's Work persistence on db, publishing nothing
// after a commit.
func NewCommittedWorks(db *jimuxorm.DB, now func() time.Time) domain.AgentWorkRepository {
	return newCommittedWorks(db, now, &workStateUpdates{reader: unavailableViews{}, logger: slog.New(slog.DiscardHandler)})
}
