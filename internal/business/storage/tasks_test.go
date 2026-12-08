package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	applicationtask "github.com/talgent-work/workbench/internal/business/storage/application/task"
)

// Lapsed Preview Copies are removed every hour on the hour and the Mapped
// View is repaired every hour at half past, UTC, on the maintenance lane;
// each run is bounded by the hour, unique within it and never retried.
func TestMaintenanceRunsEveryHour(t *testing.T) {
	tasks, err := newMaintenanceTasks()
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	for i, want := range []struct {
		kind string
		cron string
	}{
		{string(applicationtask.LapsePreviewCopies.Kind), "0 * * * *"},
		{string(applicationtask.RepairMappedView.Kind), "30 * * * *"},
	} {
		periodic := tasks[i]
		require.NoError(t, periodic.Validate())
		require.Equal(t, want.kind, periodic.Name())
		require.Equal(t, want.kind, string(periodic.Task().Kind()))
		require.Equal(t, applicationtask.MaintenanceQueue, periodic.Task().Queue())
		require.Equal(t, want.cron, periodic.Schedule().Spec())
		require.Equal(t, "UTC", periodic.Schedule().Location())
		policy := periodic.EnqueuePolicy()
		retries, set := policy.MaxRetry()
		require.True(t, set)
		require.Zero(t, retries)
		require.Equal(t, time.Hour, policy.Timeout())
		require.Equal(t, 54*time.Minute, policy.UniqueTTL())
	}
}
