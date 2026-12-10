package taskhandler_test

import (
	"context"
	"testing"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"
	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/access"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

func closeAttempt(retried int) context.Context {
	return componenttask.ContextWithExecutionInfo(context.Background(), componenttask.NewExecutionInfo(
		componenttask.WithExecutionTaskID("agent:removed-application-work:work-1"), componenttask.WithExecutionRetryCount(retried),
		componenttask.WithExecutionMaxRetry(agenttask.RemovedApplicationCloseRetries)))
}

// A removed Application's Work that keeps refusing its close is retried up to
// the ceiling: every attempt returns the refusal, and the last one ends the
// close as a failure the lane logs under the task's ID, which names the Work.
func TestARemovedApplicationsWorkCloseEndsAtItsCeilingAsAnObservableFailure(t *testing.T) {
	// The Work's definition never recorded that app-1 was removed, so every
	// close is refused.
	app := &application.Application{
		Works:       oneWork{},
		Definitions: oneDefinition{},
		Commands:    application.Commands{CloseWork: command.NewCloseWorkHandler(nil, nil, nil, nil, commandtest.NewTransactions())},
	}
	recovery := application.NewRecovery(app, nil, &commandtest.ObjectTasks{}, nil, nil, nil, nil, nil, &commandtest.Inbox{})
	recoveryLane, _ := lanes(t, recovery)
	task, err := agenttask.NewCloseRemovedApplicationWork("work-1", "app-1")
	require.NoError(t, err)
	require.Equal(t, "agent:removed-application-work:work-1", task.ID())

	for _, retried := range []int{agenttask.RemovedApplicationCloseRetries - 1, agenttask.RemovedApplicationCloseRetries} {
		err := recoveryLane.Handle(closeAttempt(retried), task)
		require.ErrorIs(t, err, access.ErrAccessDenied)
		require.NotErrorIs(t, err, componenttask.ErrPermanent, "the lane's ceiling ends the close")
	}
}

// oneWork is work-1, of definition agent-1.
type oneWork struct{ domain.AgentWorkRepository }

func (oneWork) Get(context.Context, string) (*domain.AgentWork, error) {
	return &domain.AgentWork{ID: "work-1", AgentID: "agent-1"}, nil
}

// oneDefinition is agent-1, an Agent that app-1 owns and still acts for.
type oneDefinition struct {
	domain.AgentDefinitionRepository
}

func (oneDefinition) Get(context.Context, string) (*domain.AgentDefinition, error) {
	return &domain.AgentDefinition{ID: "agent-1", Owners: []string{"app-1"}, UsageScope: domain.UsageScope{Kind: domain.ApplicationScopeKind, Reference: "app-1"}}, nil
}
