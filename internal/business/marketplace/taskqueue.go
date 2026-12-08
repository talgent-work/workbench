package marketplace

import (
	"time"

	componenttask "github.com/go-jimu/components/task"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/marketplace/application/scopemaintenance"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/tokenmaintenance"
	scmtaskprocessor "github.com/talgent-work/workbench/internal/business/marketplace/transport/taskprocessor"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
)

var TaskqueueModule = fx.Module(
	"domain.marketplace.connections.taskqueue",
	fx.Provide(
		func(p *tokenmaintenance.RefreshScanProcessor) scmtaskprocessor.RefreshScanProcessor { return p },
		func(p *tokenmaintenance.RefreshAuthorizationProcessor) scmtaskprocessor.RefreshAuthorizationProcessor {
			return p
		},
		fx.Annotate(
			scmtaskprocessor.NewRefreshScanTaskProcessor,
			fx.As(new(componenttask.Handler)),
			fx.ResultTags(pkgtaskqueue.ProcessorTag(Queue)),
		),
		fx.Annotate(
			scmtaskprocessor.NewRefreshAuthorizationTaskProcessor,
			fx.As(new(componenttask.Handler)),
			fx.ResultTags(pkgtaskqueue.ProcessorTag(Queue)),
		),
		fx.Annotate(
			newRefreshScanPeriodicTasks,
			fx.ResultTags(pkgtaskqueue.PeriodicTasksTag(Queue)),
		),
		func(p *scopemaintenance.ReconcileScanProcessor) scmtaskprocessor.ScopeReconcileScanProcessor {
			return p
		},
		func(p *scopemaintenance.ObserveProcessor) scmtaskprocessor.ScopeObserveProcessor { return p },
		fx.Annotate(
			scmtaskprocessor.NewScopeReconcileScanTaskProcessor,
			fx.As(new(componenttask.Handler)),
			fx.ResultTags(pkgtaskqueue.ProcessorTag(Queue)),
		),
		fx.Annotate(
			scmtaskprocessor.NewScopeObserveTaskProcessor,
			fx.As(new(componenttask.Handler)),
			fx.ResultTags(pkgtaskqueue.ProcessorTag(Queue)),
		),
		fx.Annotate(
			newScopeReconcilePeriodicTasks,
			fx.ResultTags(pkgtaskqueue.PeriodicTasksTag(Queue)),
		),
		registerMaintenanceTaskSchemas,
	),
)

type maintenanceTaskSchemasRegistered struct{}

func registerMaintenanceTaskSchemas(
	registry *componenttask.SchemaRegistry,
	cfg tokenmaintenance.Config,
) (maintenanceTaskSchemasRegistered, error) {
	if err := scmtaskprocessor.RegisterTaskSchemas(registry, cfg); err != nil {
		return maintenanceTaskSchemasRegistered{}, err
	}
	return maintenanceTaskSchemasRegistered{}, nil
}

func newRefreshScanPeriodicTasks(
	_ maintenanceTaskSchemasRegistered,
	cfg tokenmaintenance.Config,
	registry *componenttask.SchemaRegistry,
) ([]componenttask.Periodic, error) {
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
	task, err := registry.NewJSON(&tokenmaintenance.RefreshScanPayload{})
	if err != nil {
		return nil, err
	}
	periodic, err := componenttask.NewPeriodic(
		"scm.github_authorization_refresh_scan",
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
func newScopeReconcilePeriodicTasks(
	_ maintenanceTaskSchemasRegistered,
	registry *componenttask.SchemaRegistry,
) ([]componenttask.Periodic, error) {
	schedule, err := componenttask.IntervalSchedule(scopemaintenance.ScanInterval)
	if err != nil {
		return nil, err
	}
	task, err := registry.NewJSON(&scopemaintenance.ReconcileScanPayload{})
	if err != nil {
		return nil, err
	}
	periodic, err := componenttask.NewPeriodic("scm.provider_access_scope_reconcile_scan", schedule, task,
		componenttask.WithUnique(scopemaintenance.ScanInterval-time.Minute))
	if err != nil {
		return nil, err
	}
	return []componenttask.Periodic{periodic}, nil
}
