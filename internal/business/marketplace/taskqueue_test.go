package marketplace

import (
	"encoding/json"
	"testing"
	"time"

	componenttask "github.com/go-jimu/components/task"

	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/tokenmaintenance"
)

// The SCM maintenance scan periodic producer must use a provider-neutral
// component Periodic and keep duplicate suppression on scheduled fires.
func TestNewRefreshScanPeriodicTask_UsesMaintenanceTaskDefinition(t *testing.T) {
	cfg := tokenmaintenance.Config{
		ScanInterval:           tokenmaintenance.Duration(2 * time.Minute),
		ProactiveRefreshWindow: tokenmaintenance.Duration(30 * time.Minute),
		RequestRefreshSkew:     tokenmaintenance.Duration(5 * time.Minute),
		RefreshLeaseDuration:   tokenmaintenance.Duration(30 * time.Second),
		BatchSize:              100,
	}

	periodicTasks, err := newRefreshScanPeriodicTasks(cfg)
	if err != nil {
		t.Fatalf("new periodic tasks: %v", err)
	}
	if len(periodicTasks) != 1 {
		t.Fatalf("periodic tasks len = %d, want 1", len(periodicTasks))
	}
	periodic := periodicTasks[0]
	if periodic.Name() != "marketplace.github_authorization_refresh_scan" {
		t.Fatalf("name = %q, want marketplace.github_authorization_refresh_scan", periodic.Name())
	}
	if periodic.Schedule().Kind() != componenttask.ScheduleKindInterval {
		t.Fatalf("schedule kind = %q, want interval", periodic.Schedule().Kind())
	}
	if periodic.Schedule().Interval() != 2*time.Minute {
		t.Fatalf("interval = %s, want 2m", periodic.Schedule().Interval())
	}
	if periodic.Task().Kind() != marketplacetask.RefreshAuthorizationScan.Kind {
		t.Fatalf("task type = %q, want %q", periodic.Task().Kind(), marketplacetask.RefreshAuthorizationScan.Kind)
	}
	if periodic.Task().Queue() != "scm-maintenance" {
		t.Fatalf("queue = %q, want scm-maintenance", periodic.Task().Queue())
	}
	options := periodic.EnqueuePolicy()
	if got, want := options.UniqueTTL(), tokenmaintenance.RefreshScanUniqueTTL(cfg); got != want {
		t.Fatalf("unique ttl = %s, want %s", got, want)
	}
}

// A disabled SCM maintenance scan must be omitted from DI registration instead
// of represented by a false Enabled flag on a periodic task contract.
func TestNewRefreshScanPeriodicTasks_DisabledMaintenanceOmitsProducer(t *testing.T) {
	cfg := disabledMaintenanceConfig(t)

	periodicTasks, err := newRefreshScanPeriodicTasks(cfg)
	if err != nil {
		t.Fatalf("new periodic tasks: %v", err)
	}
	if len(periodicTasks) != 0 {
		t.Fatalf("periodic tasks len = %d, want 0", len(periodicTasks))
	}
}

func disabledMaintenanceConfig(t *testing.T) tokenmaintenance.Config {
	t.Helper()
	var cfg tokenmaintenance.Config
	if err := json.Unmarshal([]byte(`{"enabled": false}`), &cfg); err != nil {
		t.Fatalf("unmarshal disabled config: %v", err)
	}
	return cfg
}

// The scope reconciliation scans hourly on the maintenance lane, unique for
// all but a minute of its hour.
func TestScopeReconcileScanRunsHourly(t *testing.T) {
	periodicTasks, err := newScopeReconcilePeriodicTasks()
	if err != nil {
		t.Fatal(err)
	}
	if len(periodicTasks) != 1 {
		t.Fatalf("periodic tasks len = %d, want 1", len(periodicTasks))
	}
	periodic := periodicTasks[0]
	if periodic.Name() != "marketplace.provider_access_scope_reconcile_scan" || periodic.Schedule().Interval() != time.Hour ||
		periodic.Task().Kind() != marketplacetask.ReconcileAccessScopeScan.Kind || periodic.Task().Queue() != "scm-maintenance" ||
		periodic.EnqueuePolicy().UniqueTTL() != 59*time.Minute {
		t.Fatalf("periodic = %s %s %s %s %s", periodic.Name(), periodic.Schedule().Interval(), periodic.Task().Kind(), periodic.Task().Queue(), periodic.EnqueuePolicy().UniqueTTL())
	}
}
