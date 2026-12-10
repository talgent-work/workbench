//go:build integration

package agent_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/go-jimu/components/event/outbox"
	integrationmessage "github.com/go-jimu/components/message"
	componenttask "github.com/go-jimu/components/task"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	accountintegrationv1 "github.com/talgent-work/contracts/gen/go/account/integration/v1"
	agentprivatev1 "github.com/talgent-work/contracts/gen/go/agent/private/v1"
	agentpublicv1 "github.com/talgent-work/contracts/gen/go/agent/public/v1"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/agent"
	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/access"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/application/eventhandler"
	agenttask "github.com/talgent-work/workbench/internal/business/agent/application/task"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/transport/messagehandler"
)

// queuedTasks records the tasks a policy queues, with the options they were
// queued under.
type queuedTasks struct {
	mu      sync.Mutex
	tasks   []componenttask.Task
	retries []int
}

func (q *queuedTasks) Enqueue(_ context.Context, task componenttask.Task, opts ...componenttask.EnqueueOption) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.tasks = append(q.tasks, task)
	retries, _ := componenttask.NewEnqueueOptions(opts...).MaxRetry()
	q.retries = append(q.retries, retries)
	return nil
}

// Account's Application Removed queues one bounded close per unclosed Work of
// that Application, and nothing for another Application's or a person's
// Work; each close stops a running Work first, as any close does. The closes
// are queued by the must-run handler of the removal's event, after the
// removal committed, never inside its transaction.
func TestARemovedApplicationsWorksAreClosed(t *testing.T) {
	m := newLifecycleModule(t)
	recorded := make(chan domain.ApplicationRemovalRecorded, 4)
	m.options = append(m.options, fx.Invoke(fx.Annotate(func(ob *outbox.Outbox) error {
		return outbox.Bind(ob, "agent.test-application-removal-recorded", func(_ context.Context, removed domain.ApplicationRemovalRecorded) error {
			recorded <- removed
			return nil
		})
	}, fx.ParamTags(agent.OutboxTag))))
	m.start()
	desk, billing := m.as("application", supportDesk), m.as("application", billingBot)
	person := m.as("user", uuid.NewString())

	first := uuid.NewString()
	work, err := desk.start(t, first, "Answer ticket 42")
	require.NoError(t, err)
	m.runs.ready(t, m.ctx, work)
	// Further input hands the initial task input to the Work's buffer; once
	// both settled and the Turn finished, the running Work may close.
	input := uuid.NewString()
	_, err = desk.work.SendMessage(desk.ctx, &agentpublicv1.SendMessageRequest{WorkId: work, InputId: input, Text: "Also mention the deadline"})
	require.NoError(t, err)
	for _, settled := range []string{first, input} {
		m.port.settle(settled)
		require.NoError(t, m.report(&agentprivatev1.ReportRequest{ProcessId: launchedProcess, WorkId: work, Kind: agentprivatev1.FeedbackKind_FEEDBACK_KIND_INPUT_SETTLED, InputId: settled, InputOutcome: agentprivatev1.InputOutcome_INPUT_OUTCOME_COMPLETED}))
	}
	require.NoError(t, m.report(&agentprivatev1.ReportRequest{ProcessId: launchedProcess, WorkId: work, Kind: agentprivatev1.FeedbackKind_FEEDBACK_KIND_TURN_FINISHED, ObservationSequence: 20, TurnCompleted: true}))
	others := []string{}
	for _, owner := range []ownerClients{billing, person} {
		other, err := owner.start(t, uuid.NewString(), "Unrelated")
		require.NoError(t, err)
		others = append(others, other)
	}

	read := application.AdmitWorkReader{ReaderID: supportDesk, WorkID: work}
	_, err = m.app.AdmitWorkReader(m.ctx, read)
	require.NoError(t, err, "the Application reads its Work's stream while it exists")

	queued := &queuedTasks{}
	recovery := application.NewRecovery(m.app, queued, &commandtest.ObjectTasks{}, nil, nil, nil, nil, nil, m.inbox)
	closes := eventhandler.NewRemovedApplicationCloses(recovery)
	payload := &accountintegrationv1.ApplicationRemovedV1{EventId: uuid.NewString(), ApplicationId: supportDesk}
	fact, err := integrationmessage.New(integrationmessage.KindOf(payload), payload, integrationmessage.WithKey(supportDesk))
	require.NoError(t, err)
	handler := messagehandler.NewApplicationRemovedHandler(recovery)
	require.NoError(t, handler.Handle(m.ctx, fact, payload))
	require.NoError(t, handler.Handle(m.ctx, fact, payload), "a redelivered fact is applied once")
	applied, err := m.db.Table("agent_inbox_records").Where("consumer = ? AND message_id = ?", application.ApplicationRemovedConsumer, fact.ID()).Count()
	require.NoError(t, err)
	require.EqualValues(t, 1, applied, "the removal commits with its Inbox record")
	require.Empty(t, queued.tasks, "nothing is queued inside the removal's transaction")
	removed := receiveRemoval(t, recorded)
	require.Equal(t, supportDesk, removed.ApplicationID)

	// Removed Application admits nothing: a stream it still holds is refused
	// at its next re-admission, and so is every read and control.
	_, err = m.app.AdmitWorkReader(m.ctx, read)
	require.ErrorIs(t, err, access.ErrAccessDenied)
	_, err = desk.work.GetWork(desk.ctx, &agentpublicv1.GetWorkRequest{WorkId: work})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = desk.work.SendMessage(desk.ctx, &agentpublicv1.SendMessageRequest{WorkId: work, InputId: uuid.NewString(), Text: "late"})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	require.NoError(t, closes.Handle(m.ctx, removed))
	require.Len(t, queued.tasks, 1, "only the removed Application's Work is closed")
	task := queued.tasks[0]
	require.Equal(t, agenttask.CloseRemovedApplicationWork.Kind, task.Kind())
	require.Equal(t, "agent:removed-application-work:"+work, task.ID())
	require.Equal(t, agenttask.RemovedApplicationCloseRetries, queued.retries[0])

	close := recoveryTask(t, recovery, agenttask.CloseRemovedApplicationWork.Kind)
	require.NoError(t, close.Handle(m.ctx, task))
	closing, err := m.app.Works.Get(m.ctx, work)
	require.NoError(t, err)
	require.Equal(t, domain.WorkStopping, closing.State, "a running Work stops before it closes")
	require.NotEmpty(t, closing.CloseRequestReference, "the close applies once it has stopped")
	require.NoError(t, close.Handle(m.ctx, task), "a repeated close confirms it")

	for i, owner := range []ownerClients{billing, person} {
		view, err := owner.work.GetWork(owner.ctx, &agentpublicv1.GetWorkRequest{WorkId: others[i]})
		require.NoError(t, err)
		require.NotEqual(t, "closed", view.GetWork().GetState())
		untouched, err := m.app.Works.Get(m.ctx, others[i])
		require.NoError(t, err)
		require.Empty(t, untouched.CloseRequestReference, "another owner's Work is not closed")
	}

	again, err := integrationmessage.New(integrationmessage.KindOf(payload), payload, integrationmessage.WithKey(supportDesk))
	require.NoError(t, err)
	require.NoError(t, handler.Handle(m.ctx, again, payload), "another message of the fact asks again for the closes of the Works still unclosed")
	queued.tasks, queued.retries = nil, nil
	require.NoError(t, closes.Handle(m.ctx, receiveRemoval(t, recorded)))
	require.Len(t, queued.tasks, 1)
	require.Equal(t, task.ID(), queued.tasks[0].ID(), "keyed by the Work, so the queued task absorbs it")
}

// receiveRemoval waits for the next ApplicationRemovalRecorded the module's
// Outbox delivered after commit.
func receiveRemoval(t *testing.T, recorded <-chan domain.ApplicationRemovalRecorded) domain.ApplicationRemovalRecorded {
	t.Helper()
	select {
	case removed := <-recorded:
		return removed
	case <-time.After(30 * time.Second):
		t.Fatal("the removal's event was not delivered after commit")
		return domain.ApplicationRemovalRecorded{}
	}
}
