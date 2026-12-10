package marketplace

import (
	"time"

	componenttask "github.com/go-jimu/components/task"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/scopemaintenance"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/tokenmaintenance"
	"github.com/talgent-work/workbench/internal/business/marketplace/transport/taskhandler"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
)

// TaskqueueModule binds Marketplace's maintenance handlers to its lane and
// schedules their scans.
var TaskqueueModule = fx.Module(
	"domain.marketplace.connections.taskqueue",
	fx.Provide(
		fx.Annotate(newRefreshScanPeriodicTasks, fx.ResultTags(pkgtaskqueue.PeriodicTasksTag(Queue))),
		fx.Annotate(newScopeReconcilePeriodicTasks, fx.ResultTags(pkgtaskqueue.PeriodicTasksTag(Queue))),
	),
	fx.Invoke(bindMaintenance),
)

func bindMaintenance(
	schemas *componenttask.SchemaRegistry,
	lane componenttask.Registrar,
	refreshes *tokenmaintenance.RefreshScan,
	credentials *application.ProviderCredentials,
	scopes *scopemaintenance.ReconcileScan,
	connections *application.PersonalConnections,
) error {
	return taskhandler.BindMaintenance(schemas, lane, taskhandler.Maintenance{
		Refreshes: refreshes, Renewal: credentials, Scopes: scopes, Observations: connections,
	})
}

func newRefreshScanPeriodicTasks(cfg tokenmaintenance.Config) ([]componenttask.Periodic, error) {
	normalized, err := cfg.Normalize()
	if err != nil {
		return nil, err
	}
	enabled, err := normalized.EnabledValue()
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	interval := normalized.ScanInterval.Duration()
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	schedule, err := componenttask.IntervalSchedule(interval)
	if err != nil {
		return nil, err
	}
	task, err := marketplacetask.NewRefreshAuthorizationScan()
	if err != nil {
		return nil, err
	}
	periodic, err := componenttask.NewPeriodic(
		"marketplace.github_authorization_refresh_scan",
		schedule,
		task,
		componenttask.WithUnique(tokenmaintenance.RefreshScanUniqueTTL(normalized)),
	)
	if err != nil {
		return nil, err
	}
	return []componenttask.Periodic{periodic}, nil
}

// The daily reconciliation corrects scopes a lost Provider notification left
// stale; the scan runs hourly and observes scopes older than a day.
func newScopeReconcilePeriodicTasks() ([]componenttask.Periodic, error) {
	schedule, err := componenttask.IntervalSchedule(scopemaintenance.ScanInterval)
	if err != nil {
		return nil, err
	}
	task, err := marketplacetask.NewReconcileAccessScopeScan()
	if err != nil {
		return nil, err
	}
	periodic, err := componenttask.NewPeriodic("marketplace.provider_access_scope_reconcile_scan", schedule, task,
		componenttask.WithUnique(scopemaintenance.ScanInterval-time.Minute))
	if err != nil {
		return nil, err
	}
	return []componenttask.Periodic{periodic}, nil
}
