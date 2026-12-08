package taskhandler_test

import (
	"context"
	"errors"
	"testing"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"
	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
)

type refusingStorage struct {
	command.StoragePort
	requests int
}

func (s *refusingStorage) RequestWorkReclamation(context.Context, string) error {
	s.requests++
	return errors.New("storage unavailable")
}

// attempt is the context of a task attempt after retried failed ones.
func attempt(retried int) context.Context {
	return componenttask.ContextWithExecutionInfo(context.Background(), componenttask.NewExecutionInfo(
		componenttask.WithExecutionTaskID("agent:workspace-reclamation:work-1"), componenttask.WithExecutionRetryCount(retried), componenttask.WithExecutionMaxRetry(agenttask.ReclamationRetries)))
}

// A Work Reclamation Request Storage keeps refusing is retried up to its
// ceiling: every attempt delivers the request once and returns Storage's
// refusal, and the last one ends the reclamation as a failure the lane logs
// under the task's ID, which names the Work.
func TestAReclamationRequestEndsAtItsCeilingAsAnObservableFailure(t *testing.T) {
	storage := &refusingStorage{}
	recovery := application.NewRecovery(&application.Application{}, nil, &commandtest.ObjectTasks{}, nil, nil, nil, storage, nil, &commandtest.Inbox{})
	recoveryLane, _ := lanes(t, recovery)
	task, err := agenttask.NewRequestWorkReclamation("work-1")
	require.NoError(t, err)
	require.Equal(t, "agent:workspace-reclamation:work-1", task.ID())

	for _, retried := range []int{agenttask.ReclamationRetries - 1, agenttask.ReclamationRetries} {
		err := recoveryLane.Handle(attempt(retried), task)
		require.EqualError(t, err, "storage unavailable")
		require.NotErrorIs(t, err, componenttask.ErrPermanent, "the lane's ceiling ends the request")
	}
	require.Equal(t, 2, storage.requests)
}
