package agent

import (
	"context"
	"errors"
	"testing"

	domainevent "github.com/go-jimu/components/event"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

type recordedEvents struct {
	dispatched []domainevent.Event
	err        error
}

func (r *recordedEvents) Dispatch(ctx context.Context, e domainevent.Event) error {
	return r.DispatchAll(ctx, []domainevent.Event{e})
}
func (r *recordedEvents) DispatchAll(_ context.Context, events []domainevent.Event) error {
	if r.err != nil {
		return r.err
	}
	r.dispatched = append(r.dispatched, events...)
	return nil
}

// A saved Root dispatches the events it recorded once, in the save's
// transaction, and a dispatch error fails the save.
func TestASavedRootDispatchesItsEventsOnce(t *testing.T) {
	events := &recordedEvents{}
	work := &domain.AgentWork{ID: "work", Events: domain.NewEventCollection()}
	work.Events.Add(domain.WorkExecutionEnded{WorkID: "work"})
	require.NoError(t, dispatchRecorded(context.Background(), events, work.Events))
	require.Equal(t, []domainevent.Event{domain.WorkExecutionEnded{WorkID: "work"}}, events.dispatched)
	require.NoError(t, dispatchRecorded(context.Background(), events, work.Events))
	require.Len(t, events.dispatched, 1, "drained events are not dispatched again")
	require.NoError(t, dispatchRecorded(context.Background(), events, nil), "a Root loaded without events dispatches none")

	events.err = errors.New("records not written")
	work.Events.Add(domain.WorkClosingEntered{WorkID: "work"})
	require.ErrorIs(t, dispatchRecorded(context.Background(), events, work.Events), events.err)
}
