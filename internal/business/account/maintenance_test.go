package account

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	applicationtask "github.com/talgent-work/workbench/internal/business/account/application/task"
)

// Account rotates its signing keys hourly and forgets replaced refresh
// secrets daily, in UTC; each run is bounded, unique within its interval and
// never retried, so a failed run is replaced by the next.
func TestMaintenanceIsScheduledHourlyAndDaily(t *testing.T) {
	tasks, err := newMaintenanceTasks()
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	for i, want := range []struct {
		kind     string
		cron     string
		interval time.Duration
	}{
		{string(applicationtask.RotateSigningKeys.Kind), "0 * * * *", time.Hour},
		{string(applicationtask.ForgetReplacedRefreshSecrets.Kind), "0 0 * * *", 24 * time.Hour},
	} {
		periodic := tasks[i]
		require.Equal(t, want.kind, periodic.Name())
		require.Equal(t, want.kind, string(periodic.Task().Kind()))
		require.Equal(t, applicationtask.MaintenanceQueue, periodic.Task().Queue())
		require.Equal(t, want.cron, periodic.Schedule().Spec())
		require.Equal(t, "UTC", periodic.Schedule().Location())
		policy := periodic.EnqueuePolicy()
		retries, set := policy.MaxRetry()
		require.True(t, set)
		require.Zero(t, retries)
		require.Equal(t, 10*time.Minute, policy.Timeout())
		require.Equal(t, want.interval*9/10, policy.UniqueTTL())
	}
}
