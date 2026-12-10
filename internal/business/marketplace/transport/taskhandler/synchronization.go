// Package taskhandler runs Marketplace's tasks, each by one Application use
// case.
package taskhandler

import (
	"context"

	componenttask "github.com/go-jimu/components/task"

	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
)

// CatalogSynchronization is the use case SynchronizeCatalogHandler delegates
// to.
type CatalogSynchronization interface {
	Execute(ctx context.Context, runID string) error
}

// SynchronizeCatalogHandler synchronizes the Plugin catalog: the reserved
// run the payload names, or a periodic one.
type SynchronizeCatalogHandler struct{ app CatalogSynchronization }

func NewSynchronizeCatalogHandler(app CatalogSynchronization) *SynchronizeCatalogHandler {
	return &SynchronizeCatalogHandler{app: app}
}

func (h *SynchronizeCatalogHandler) Handle(ctx context.Context, _ componenttask.Task, payload *marketplacetaskv1.SynchronizeCatalogTaskV1) error {
	return h.app.Execute(ctx, payload.GetRunId())
}

// BindSynchronization binds the catalog synchronization's handler to
// Marketplace's lane.
func BindSynchronization(schemas *componenttask.SchemaRegistry, lane componenttask.Registrar, app CatalogSynchronization) error {
	return componenttask.Bind(schemas, lane, marketplacetask.SynchronizeCatalog, NewSynchronizeCatalogHandler(app).Handle)
}
