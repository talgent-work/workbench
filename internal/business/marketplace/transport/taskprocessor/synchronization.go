package taskprocessor

import (
	"context"
	"fmt"

	componenttask "github.com/go-jimu/components/task"
	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	catalogtask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
	"google.golang.org/protobuf/proto"
)

func NewSynchronizationProcessor(app *application.CatalogSynchronization) componenttask.Handler {
	return componenttask.NewRawHandler(catalogtask.SynchronizationType, func(ctx context.Context, task componenttask.Task) error {
		payload := &marketplacetaskv1.SynchronizeCatalogTaskV1{}
		if err := proto.Unmarshal(task.Payload(), payload); err != nil {
			return fmt.Errorf("%w: malformed synchronization task", componenttask.ErrPermanent)
		}
		return app.Execute(ctx, payload.GetRunId())
	})
}
