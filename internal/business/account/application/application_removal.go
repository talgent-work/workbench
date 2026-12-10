package application

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/account/domain"
)

// RemoveApplication names an Application its owner removes.
type RemoveApplication struct {
	Owner         string
	ApplicationID string
}

// RemoveApplication removes the Application for good: every Client Secret
// ends in the same commit, so the grant refuses it at once, and tokens it
// already obtained stop at their short expiry. Application Removed commits
// with the removal and is published until the broker accepts it: Agent
// closes the Application's Works on it.
func (a *Application) RemoveApplication(ctx context.Context, cmd RemoveApplication) error {
	// A concurrent change by the owner commits first; the repeat reloads.
	return retryOnceOnConflict(func() error {
		owner, found, err := a.applicationFor(ctx, cmd.Owner, cmd.ApplicationID)
		if err != nil {
			return err
		}
		if err := found.Remove(owner, a.now()); err != nil {
			return err
		}
		return a.saveApplication(ctx, found)
	})
}

// saveApplication saves the Application and dispatches the events it
// recorded in one transaction, so its change and the records of its events
// commit or roll back together; a dispatch error rolls the change back.
func (a *Application) saveApplication(ctx context.Context, changed *domain.Application) error {
	return a.transactions.Within(ctx, func(ctx context.Context) error {
		return a.commitApplication(ctx, changed)
	})
}

// commitApplication saves the Application and dispatches its events in the
// transaction ctx is in.
func (a *Application) commitApplication(ctx context.Context, changed *domain.Application) error {
	if err := a.applications.Save(ctx, changed); err != nil {
		return err
	}
	if changed.Events == nil {
		return nil
	}
	return a.events.DispatchAll(ctx, changed.Events.Drain())
}
