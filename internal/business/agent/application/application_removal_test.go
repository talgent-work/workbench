package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// applicationAgent is the one AgentDefinition of a removed Application,
// losing its next conflicts saves to a concurrent change.
type applicationAgent struct {
	domain.AgentDefinitionRepository
	query.AgentDefinitionQueryRepository
	definition domain.AgentDefinition
	conflicts  int
	saves      int
}

func (a *applicationAgent) FindForPurpose(context.Context, query.GetAgentDefinitionForPurpose) (string, error) {
	return a.definition.ID, nil
}

func (a *applicationAgent) Get(context.Context, string) (*domain.AgentDefinition, error) {
	loaded := a.definition
	return &loaded, nil
}

func (a *applicationAgent) Save(_ context.Context, definition *domain.AgentDefinition) error {
	a.saves++
	if a.conflicts > 0 {
		a.conflicts--
		return domain.ErrConcurrentModification
	}
	a.definition = *definition
	return nil
}

// unclosedWorks lists one unclosed Work of every Application.
type unclosedWorks struct{ query.WorkQueryRepository }

func (unclosedWorks) ListWorkViews(_ context.Context, filter query.WorkListFilter) ([]query.WorkSummary, error) {
	if filter.AfterID != "" {
		return nil, nil
	}
	return []query.WorkSummary{{WorkID: "work-1"}}, nil
}

// Application Removed records the removal and queues its Works' closes in
// the message's Inbox transaction: a definition changed concurrently fails
// the message, with no retry inside the transaction, and the consumer's
// retry applies it; a message applied queues nothing again.
func TestAnApplicationRemovalAppliesOnceInItsInbox(t *testing.T) {
	ctx := context.Background()
	definition, err := domain.NewAgentDefinition(domain.ApplicationDefinitionInput("support-desk", "Support Desk"))
	require.NoError(t, err)
	definition.ID = "agent-1"
	agent := &applicationAgent{definition: *definition, conflicts: 1}
	app := &application.Application{Transactions: commandtest.NewTransactions(), Definitions: agent, DefinitionQueries: agent, WorkQueries: unclosedWorks{}}
	f := newRecoveryFixture(app, executionLookups{}, nil)

	require.ErrorIs(t, f.recovery.ApplicationRemoved(ctx, "removed", "support-desk"), domain.ErrConcurrentModification)
	require.Equal(t, 1, agent.saves, "a conflict goes back to the consumer, not retried in the transaction")
	require.False(t, agent.definition.ApplicationRemoved)
	require.Empty(t, f.enqueuer.keys, "nothing is queued for a removal not recorded")

	require.NoError(t, f.recovery.ApplicationRemoved(ctx, "removed", "support-desk"))
	require.True(t, agent.definition.ApplicationRemoved)
	require.Len(t, f.enqueuer.keys, 1)

	require.NoError(t, f.recovery.ApplicationRemoved(ctx, "removed", "support-desk"))
	require.Len(t, f.enqueuer.keys, 1, "a message applied queues nothing again")
	require.Equal(t, 2, f.inbox.Runs)
}
