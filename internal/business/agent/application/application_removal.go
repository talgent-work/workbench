package application

import (
	"context"
	"strings"

	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// ApplicationRemovedConsumer names the Inbox records of Application Removed.
const ApplicationRemovedConsumer = "agent.application-removed"

// ApplicationRemoved follows Account's fact that an Application was removed
// for good (Close removed Application's Works): each Work the Application owns
// that is not closed yet gets its own close task, keyed by the Work, so a
// repeated or reordered fact queues nothing twice. Agent keeps no obligation
// for these closes: a lost fact leaves the Works open, undrivable, until
// their idle timeout stops them.
//
// The removal is recorded on the Application's Agent in the message's Inbox
// transaction, whose message ID it is given, and the closes are queued in
// it, after the record their tasks check: a queue that fails rolls the
// record back for the message's retry, which queues again under the same
// keys. A definition changed concurrently fails the message, which the
// consumer retries in a new transaction.
func (r *Recovery) ApplicationRemoved(ctx context.Context, messageID, applicationID string) error {
	applicationID = strings.TrimSpace(applicationID)
	if applicationID == "" {
		return domain.ErrInvalidWork
	}
	// An Application that never needed its Agent has no Work either.
	found, exists, err := r.app.FindApplicationAgent(ctx, applicationID)
	if err != nil || !exists {
		return err
	}
	_, err = r.inbox.Within(ctx, ApplicationRemovedConsumer, messageID, func(ctx context.Context) error {
		// First the Application stops acting as its Agent's Owner, so no
		// stream, read or control it still holds is admitted again; then its
		// Works close.
		if err := r.recordApplicationRemoved(ctx, found.AgentID); err != nil {
			return err
		}
		return r.closeApplicationWorks(ctx, applicationID)
	})
	return err
}

// closeApplicationWorks queues the close of every unclosed Work the
// Application owns, each keyed by its Work.
func (r *Recovery) closeApplicationWorks(ctx context.Context, applicationID string) error {
	unclosed := false
	list := func(ctx context.Context, after string, limit int) ([]string, error) {
		works, err := r.app.WorkQueries.ListWorkViews(ctx, query.WorkListFilter{AgentOwner: applicationID, Archived: &unclosed, AfterID: after, Limit: limit})
		ids := make([]string, 0, len(works))
		for _, work := range works {
			ids = append(ids, work.WorkID)
		}
		return ids, err
	}
	closeWork := func(ctx context.Context, workID string) error {
		task, err := agenttask.NewCloseRemovedApplicationWork(workID, applicationID)
		if err != nil {
			return err
		}
		return r.enqueuer.Enqueue(ctx, task, agenttask.RemovedApplicationClose()...)
	}
	return sweep(ctx, list, closeWork, identity)
}

// recordApplicationRemoved records the removal on the Application's Agent
// (Removed Application admits nothing) once.
func (r *Recovery) recordApplicationRemoved(ctx context.Context, agentID string) error {
	definition, err := r.app.Definitions.Get(ctx, agentID)
	if err != nil {
		return err
	}
	changed, err := definition.RecordApplicationRemoved()
	if err != nil || !changed {
		return err
	}
	return r.app.Definitions.Save(ctx, definition)
}

// CloseRemovedApplicationWork closes one Work of a removed Application, as its
// queued task asks.
func (r *Recovery) CloseRemovedApplicationWork(ctx context.Context, applicationID, workID string) error {
	_, definition, err := r.app.WorkWithDefinition(ctx, workID)
	if err != nil {
		return err
	}
	return r.app.Commands.CloseWork.CloseForRemovedApplication(ctx, definition, applicationID, workID)
}
