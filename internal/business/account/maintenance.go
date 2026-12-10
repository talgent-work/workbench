package account

import (
	"context"
	"fmt"
	"time"

	componenttask "github.com/go-jimu/components/task"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/account/application"
	applicationtask "github.com/talgent-work/workbench/internal/business/account/application/task"
	"github.com/talgent-work/workbench/internal/business/account/transport/taskhandler"
)

// MaintenanceQueue is the taskqueue module Account rotates signing keys and
// forgets replaced refresh secrets on.
const MaintenanceQueue = applicationtask.MaintenanceQueue

// provisionSigningKey provisions the first signing key before the process
// serves, so the first sign-in finds one; the hourly task keeps them rotated.
// Every replica runs it; it is idempotent across replicas.
func provisionSigningKey(lc fx.Lifecycle, app *application.Application) {
	lc.Append(fx.Hook{OnStart: func(ctx context.Context) error {
		if err := app.RotateSigningKeys(ctx); err != nil {
			return fmt.Errorf("account signing keys: %w", err)
		}
		return nil
	}})
}

// bindMaintenance binds Account's task handlers to its maintenance lane.
func bindMaintenance(schemas *componenttask.SchemaRegistry, maintenance componenttask.Registrar, app *application.Application) error {
	return taskhandler.Bind(schemas, maintenance, app)
}

// newMaintenanceTasks are Account's periodic tasks: rotating signing keys
// every hour on the hour, UTC (Keys outlive their tokens), and forgetting
// replaced refresh secrets every 24 hours at midnight, UTC. Every replica's
// scheduler fires each; uniqueness keeps one run per interval, a run is
// bounded well within it, so a stuck one never overlaps the next, and a
// failed run is replaced by the next.
func newMaintenanceTasks() ([]componenttask.Periodic, error) {
	rotate, err := periodic(applicationtask.NewRotateSigningKeys, "0 * * * *", time.Hour)
	if err != nil {
		return nil, err
	}
	forget, err := periodic(applicationtask.NewForgetReplacedRefreshSecrets, "0 0 * * *", 24*time.Hour)
	if err != nil {
		return nil, err
	}
	return []componenttask.Periodic{rotate, forget}, nil
}

func periodic(build func() (componenttask.Task, error), cron string, interval time.Duration) (componenttask.Periodic, error) {
	schedule, err := componenttask.CronSchedule(cron, componenttask.WithLocation("UTC"))
	if err != nil {
		return componenttask.Periodic{}, err
	}
	queued, err := build()
	if err != nil {
		return componenttask.Periodic{}, err
	}
	return componenttask.NewPeriodic(string(queued.Kind()), schedule, queued,
		componenttask.WithMaxRetry(0), componenttask.WithTimeout(10*time.Minute), componenttask.WithUnique(interval*9/10))
}
