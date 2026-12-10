package storage

import (
	"time"

	componenttask "github.com/go-jimu/components/task"

	"github.com/talgent-work/workbench/internal/business/storage/application"
	applicationtask "github.com/talgent-work/workbench/internal/business/storage/application/task"
	"github.com/talgent-work/workbench/internal/business/storage/transport/taskhandler"
)

// bindPreviews binds Storage's rendering handler to its preview lane.
func bindPreviews(schemas *componenttask.SchemaRegistry, previews componenttask.Registrar, app *application.Application) error {
	return taskhandler.BindPreviews(schemas, previews, app)
}

// bindMaintenance binds Storage's maintenance handlers to its maintenance
// lane.
func bindMaintenance(schemas *componenttask.SchemaRegistry, maintenance componenttask.Registrar, app *application.Application) error {
	return taskhandler.BindMaintenance(schemas, maintenance, app)
}

// maintenanceInterval is how often lapsed Preview Copies are removed and the
// Mapped View is repaired.
const maintenanceInterval = time.Hour

// newMaintenanceTasks are Storage's periodic tasks: removing lapsed Preview
// Copies and recorded failures every hour on the hour, UTC, and repairing
// the Mapped View every hour at half past, apart from the lapse. Every
// replica's scheduler fires each; uniqueness keeps one run per hour, and a
// failed run is replaced by the next.
func newMaintenanceTasks() ([]componenttask.Periodic, error) {
	lapse, err := hourly(applicationtask.NewLapsePreviewCopies, "0 * * * *")
	if err != nil {
		return nil, err
	}
	repair, err := hourly(applicationtask.NewRepairMappedView, "30 * * * *")
	if err != nil {
		return nil, err
	}
	return []componenttask.Periodic{lapse, repair}, nil
}

func hourly(build func() (componenttask.Task, error), cron string) (componenttask.Periodic, error) {
	schedule, err := componenttask.CronSchedule(cron, componenttask.WithLocation("UTC"))
	if err != nil {
		return componenttask.Periodic{}, err
	}
	queued, err := build()
	if err != nil {
		return componenttask.Periodic{}, err
	}
	return componenttask.NewPeriodic(string(queued.Kind()), schedule, queued,
		componenttask.WithMaxRetry(0), componenttask.WithTimeout(maintenanceInterval), componenttask.WithUnique(maintenanceInterval*9/10))
}
