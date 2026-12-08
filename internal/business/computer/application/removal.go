package application

import (
	"context"
	"time"

	"github.com/talgent-work/workbench/internal/business/computer/domain"
)

// RemoveComputer removes one of the person's own Managed Computers for good;
// another person's is not found. Its credential is revoked, and every Desk
// on it leaves in the same commit, so none of its runs starts or waits on
// it. Its machine's connection is ended by the next check of it, and Agent
// takes the removal as the loss of every Work's execution environment on it.
// Removing it again changes nothing.
func (a *Application) RemoveComputer(ctx context.Context, ownerID, computerID string) error {
	removed := false
	err := retryConcurrent(ctx, func() error {
		removed = false
		return a.transactions.Within(ctx, func(ctx context.Context) error {
			computer, err := a.computers.Get(ctx, computerID)
			if err != nil {
				return err
			}
			if computer.Kind != domain.KindManaged || computer.OwnerID != ownerID {
				return domain.ErrComputerNotFound
			}
			now := a.now()
			if err := computer.Remove(now); err != nil {
				return err
			}
			events := recorded([]*domain.Computer{computer}, nil)
			if len(events) == 0 {
				return nil
			}
			left, err := a.vacateDesks(ctx, computer, now)
			if err != nil {
				return err
			}
			if err := a.computers.Save(ctx, computer); err != nil {
				return err
			}
			removed = true
			return a.events.DispatchAll(ctx, append(events, left...))
		})
	})
	if err == nil && removed {
		a.logger.InfoContext(ctx, "computer: removed", "computer_id", computerID)
	}
	return err
}

// vacateDesks makes every Desk on a removed Computer leave, its room or its
// place in line returning to the Computer (Vacate Removed Desks), and
// returns the events of their leaving.
func (a *Application) vacateDesks(ctx context.Context, computer *domain.Computer, now time.Time) ([]domain.Event, error) {
	desks, err := a.desks.ListOpen(ctx, computer.ID)
	if err != nil {
		return nil, err
	}
	var left []domain.Event
	for _, desk := range desks {
		desk.Leave(now)
		events := desk.Events.Drain()
		vacated, ok := lastVacated(events)
		if !ok {
			continue
		}
		if err := computer.FreeDesk(vacated); err != nil {
			return nil, err
		}
		if err := a.desks.Save(ctx, desk); err != nil {
			return nil, err
		}
		left = append(left, events...)
	}
	return left, nil
}
