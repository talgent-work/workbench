// Package eventhandler reacts to Computer's own Domain Events: each handler
// takes one event and delegates to one use case, and the context's Outbox
// runs it after the commit that recorded the event until it succeeds.
package eventhandler

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/computer/domain"
)

// VacateRemovedDesksName names the handler's Outbox records; it never changes.
const VacateRemovedDesksName = "computer.vacate-removed-desks"

// RemovedDesks makes every Desk on a removed Computer leave.
type RemovedDesks interface {
	VacateRemovedDesks(ctx context.Context, removed domain.ComputerRemoved) error
}

// VacateRemovedDesks applies the Policy Vacate Removed Desks once a
// Computer's removal committed. Each Desk leaves in its own commit, so a run
// that fails part way leaves the removal standing and the next run vacates
// the Desks still open.
type VacateRemovedDesks struct {
	desks RemovedDesks
}

func NewVacateRemovedDesks(desks RemovedDesks) *VacateRemovedDesks {
	return &VacateRemovedDesks{desks: desks}
}

func (h *VacateRemovedDesks) Handle(ctx context.Context, removed domain.ComputerRemoved) error {
	return h.desks.VacateRemovedDesks(ctx, removed)
}
