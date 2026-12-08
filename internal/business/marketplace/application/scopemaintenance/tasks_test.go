package scopemaintenance

import (
	"context"
	"testing"
	"time"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"

	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
)

type recordingEnqueuer struct {
	keys      []string
	observed  []string
	kinds     []componenttask.Kind
	processAt []time.Time
}

func (e *recordingEnqueuer) Enqueue(_ context.Context, task componenttask.Task, opts ...componenttask.EnqueueOption) error {
	payload := &marketplacetaskv1.ObserveAccessScopeTaskV1{}
	if err := componenttask.DecodeProto(task, payload); err != nil {
		return err
	}
	e.observed = append(e.observed, payload.GetAuthorizationId())
	e.kinds = append(e.kinds, task.Kind())
	e.keys = append(e.keys, task.ID())
	e.processAt = append(e.processAt, componenttask.NewEnqueueOptions(opts...).ProcessAt())
	return nil
}

// Intent (real): requests within one window share an observation that runs
// after the window; a request during a running observation gets a later one.
func TestScheduleObservationGroupsRequestsByWindow(t *testing.T) {
	enqueuer := &recordingEnqueuer{}
	scheduler := NewScheduler(enqueuer)
	start := time.Date(2026, 10, 13, 8, 0, 1, 0, time.UTC)
	for _, offset := range []time.Duration{0, 3 * time.Second, 6 * time.Second} {
		scheduler.now = func() time.Time { return start.Add(offset) }
		require.NoError(t, scheduler.ScheduleAccessScopeObservation(t.Context(), "auth-1"))
	}
	require.Equal(t, enqueuer.keys[0], enqueuer.keys[1])
	require.NotEqual(t, enqueuer.keys[1], enqueuer.keys[2])
	require.Equal(t, time.Date(2026, 10, 13, 8, 0, 5, 0, time.UTC), enqueuer.processAt[0])
	require.Equal(t, time.Date(2026, 10, 13, 8, 0, 10, 0, time.UTC), enqueuer.processAt[2])
	require.Equal(t, []string{"auth-1", "auth-1", "auth-1"}, enqueuer.observed)
	require.Equal(t, marketplacetask.ObserveAccessScope.Kind, enqueuer.kinds[0])
	require.Equal(t, "access-scope:auth-1:1791878400", enqueuer.keys[0])
	require.ErrorIs(t, scheduler.ScheduleAccessScopeObservation(t.Context(), ""), ErrInvalidPayload)
}
