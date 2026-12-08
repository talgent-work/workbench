package taskhandler_test

import (
	"context"
	"slices"
	"testing"
	"time"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"
	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/transport/taskhandler"
)

// observed records each observation the reconciliation makes of a queued
// execution, which decides no step, so every task ends at its decision.
type observed struct {
	command.ExecutionEnvironmentPort
	ids []string
}

func (o *observed) Observe(_ context.Context, execution *domain.AgentExecution) (domain.EnvironmentObservation, error) {
	o.ids = append(o.ids, execution.ID)
	return domain.EnvironmentObservation{}, nil
}

type executions struct {
	domain.AgentExecutionRepository
	execution *domain.AgentExecution
}

func (e executions) Get(_ context.Context, id string) (*domain.AgentExecution, error) {
	if id != e.execution.ID {
		return nil, domain.ErrExecutionNotFound
	}
	copied := *e.execution
	return &copied, nil
}

type unseated struct{ command.ComputerPort }

func (unseated) DeskSeated(context.Context, string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

// recovery reconciles one queued execution through environments.
func recovery(t *testing.T, environments *observed) (*application.Recovery, string) {
	t.Helper()
	queued, err := domain.BeginExecution(domain.ExecutionBeginning{
		Admitted:    domain.WorkStartAdmitted{WorkID: "work-1", StartAdmittedAt: time.Now(), DeskID: "desk-1", Waiting: true},
		Launch:      domain.LaunchSpecification{WorkID: "work-1", RepresentedPerson: "owner", AgentHarness: "claude-code"},
		Realization: domain.RealizationCloud,
	})
	require.NoError(t, err)
	repository := executions{execution: queued}
	reconciliation := command.NewReconcileExecutionHandler(time.Now, domain.LeaseTerms{}, commandtest.CreationWaits, repository, environments, nil, unseated{}, nil, commandtest.NewTransactions())
	return application.NewRecovery(&application.Application{}, nil, &commandtest.ObjectTasks{}, repository, nil, reconciliation, nil, nil, &commandtest.Inbox{}), queued.ID
}

// lane records what is bound to it and runs it.
type lane struct {
	*componenttask.Router
	bound []componenttask.Kind
}

func (l *lane) Register(handler componenttask.Handler) error {
	l.bound = append(l.bound, handler.Kind())
	return l.Router.Register(handler)
}

// lanes are Agent's recovery and preparation lanes with every handler bound.
func lanes(t *testing.T, recovery taskhandler.Recovery) (recoveryLane, preparationLane *lane) {
	t.Helper()
	recoveryLane, preparationLane = &lane{Router: componenttask.NewRouter()}, &lane{Router: componenttask.NewRouter()}
	require.NoError(t, taskhandler.BindRecovery(componenttask.NewSchemaRegistry(), recoveryLane, recovery))
	require.NoError(t, taskhandler.BindPreparation(componenttask.NewSchemaRegistry(), preparationLane, recovery.(taskhandler.LongExecutionStep)))
	return recoveryLane, preparationLane
}

// The reconciliation task delegates its execution once.
func TestReconcileTaskDelegatesItsExecutionOnce(t *testing.T) {
	environments := &observed{}
	recovery, id := recovery(t, environments)
	task, err := agenttask.NewReconcileExecution(id)
	require.NoError(t, err)
	recoveryLane, _ := lanes(t, recovery)
	require.NoError(t, recoveryLane.Handle(context.Background(), task))
	require.Equal(t, []string{id}, environments.ids)
}

// The long step task is served only by the preparation workers, and decides
// its execution again before taking a step.
func TestLongStepTaskRunsOnlyOnThePreparationWorkers(t *testing.T) {
	environments := &observed{}
	recovery, id := recovery(t, environments)
	recoveryLane, preparationLane := lanes(t, recovery)
	require.NotContains(t, recoveryLane.bound, agenttask.RunLongExecutionStep.Kind, "no recovery worker waits for a long step")
	task, err := agenttask.NewRunLongExecutionStep(id)
	require.NoError(t, err)
	require.NoError(t, preparationLane.Handle(context.Background(), task))
	require.Equal(t, []string{id}, environments.ids)
}

// removedTypes are the task types Agent no longer enqueues, by the workers
// that served them.
var removedTypes = []struct {
	preparation bool
	kind        componenttask.Kind
}{
	{false, "agent.allocation.reconcile.v1"},
	{false, "agent.allocation.reconnect.v1"},
	{false, "agent.allocation.observe-sandbox.v1"},
	{false, "agent.allocation.deliver-credentials.v1"},
	{false, "agent.allocation.sync-inputs.v1"},
	{false, "agent.work-creation.recover.v1"},
	{false, "agent.continuation.recover.v1"},
	{true, "agent.allocation.prepare.v1"},
	{true, "agent.initial-execution.prepare.v1"},
}

// Agent's lanes serve exactly the seven tasks it enqueues or schedules, each
// on its own lane: Reconcile execution, Recover Work, Request workspace
// reclamation, Close removed Application's Work, Deliver input change notice
// and the Recovery sweep on the recovery lane, and Run long execution step on
// the preparation lane.
func TestAgentServesSevenTasks(t *testing.T) {
	recovery, _ := recovery(t, &observed{})
	removed := map[componenttask.Kind]bool{}
	for _, step := range removedTypes {
		removed[step.kind] = true
	}
	served := func(l *lane) []componenttask.Kind {
		var kinds []componenttask.Kind
		for _, kind := range l.bound {
			if !removed[kind] {
				kinds = append(kinds, kind)
			}
		}
		return kinds
	}
	recoveryLane, preparationLane := lanes(t, recovery)
	require.ElementsMatch(t, []componenttask.Kind{agenttask.ReconcileExecution.Kind, agenttask.RecoverWork.Kind, agenttask.RequestWorkReclamation.Kind,
		agenttask.CloseRemovedApplicationWork.Kind, agenttask.DeliverInputChangeNotice.Kind, agenttask.SweepRecovery.Kind}, served(recoveryLane))
	require.Equal(t, []componenttask.Kind{agenttask.RunLongExecutionStep.Kind}, served(preparationLane))
	for _, def := range []componenttask.Definition{agenttask.ReconcileExecution, agenttask.RecoverWork, agenttask.RequestWorkReclamation,
		agenttask.CloseRemovedApplicationWork, agenttask.DeliverInputChangeNotice, agenttask.SweepRecovery} {
		require.Equal(t, agenttask.RecoveryQueue, def.Queue, def.Kind)
	}
	require.Equal(t, agenttask.PreparationQueue, agenttask.RunLongExecutionStep.Queue)
}

// A task queued under a type no longer enqueued is dropped without
// delegating, rather than retried without end; the sweep recovers its object.
func TestTasksOfRemovedTypesAreDropped(t *testing.T) {
	environments := &observed{}
	recovery, id := recovery(t, environments)
	recoveryLane, preparationLane := lanes(t, recovery)
	for _, removed := range removedTypes {
		serving := recoveryLane
		if removed.preparation {
			serving = preparationLane
		}
		// The removed payloads carried the execution's identity as field 1.
		queued, err := componenttask.New(componenttask.Definition{Kind: removed.kind}, []byte{0x0a, 0x01, 0x78}, componenttask.WithID("agent:allocation:"+id))
		require.NoError(t, err)
		require.NoError(t, serving.Handle(context.Background(), queued), removed.kind)
	}
	require.Empty(t, environments.ids)
}

// A malformed task can never run: it ends at once without delegating. The
// lane archives it, and the next wake of its object replaces it.
func TestMalformedRecoveryTaskEndsWithoutDelegating(t *testing.T) {
	environments := &observed{}
	recovery, _ := recovery(t, environments)
	recoveryLane, preparationLane := lanes(t, recovery)
	for _, serving := range []*lane{recoveryLane, preparationLane} {
		for _, kind := range serving.bound {
			malformed, err := componenttask.New(componenttask.Definition{Kind: kind}, []byte{0xff, 0xff},
				componenttask.WithID("agent:allocation:id"), componenttask.WithPayloadCodec(componenttask.ProtoCodec))
			require.NoError(t, err)
			err = serving.Handle(context.Background(), malformed)
			if slices.Contains(retired, kind) {
				require.NoError(t, err, kind)
				continue
			}
			require.ErrorIs(t, err, componenttask.ErrPermanent, kind)
		}
	}
	require.Empty(t, environments.ids)
}

// retired are the removed kinds, which decode nothing.
var retired = func() []componenttask.Kind {
	kinds := make([]componenttask.Kind, 0, len(removedTypes))
	for _, removed := range removedTypes {
		kinds = append(kinds, removed.kind)
	}
	return kinds
}()
