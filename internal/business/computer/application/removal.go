package application

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/computer/domain"
)

// RemoveComputer removes one of the person's own Managed Computers for good;
// another person's is not found. Its credential is revoked and it admits no
// run from the commit on; every Desk on it then leaves through
// VacateRemovedDesks. Its machine's connection is ended by the next check of
// it, and Agent takes the removal as the loss of every Work's execution
// environment on it. Removing it again changes nothing.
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
			if err := a.computers.Save(ctx, computer); err != nil {
				return err
			}
			removed = true
			return a.events.DispatchAll(ctx, events)
		})
	})
	if err == nil && removed {
		a.logger.InfoContext(ctx, "computer: removed", "computer_id", computerID)
	}
	return err
}

// VacateRemovedDesks applies Vacate Removed Desks once a Computer's removal
// committed: every Desk still open on it leaves as LeaveDesk makes it, its
// room or its place in line returning to the Computer in the same commit
// (Atomic departure). A removed Computer seats nobody, and a Desk that
// already left is not listed, so a repeated run changes nothing.
func (a *Application) VacateRemovedDesks(ctx context.Context, removed domain.ComputerRemoved) error {
	desks, err := a.desks.ListOpen(ctx, removed.ComputerID)
	if err != nil {
		return err
	}
	for _, desk := range desks {
		if err := a.LeaveDesk(ctx, desk.ID); err != nil {
			return err
		}
	}
	return nil
}
