// Package taskhandler runs Storage's tasks, each by one Application use case.
package taskhandler

import (
	"context"
	"errors"
	"fmt"

	componenttask "github.com/go-jimu/components/task"

	storagetaskv1 "github.com/talgent-work/workbench/gen/storage/task/v1"
	"github.com/talgent-work/workbench/internal/business/storage/application"
	applicationtask "github.com/talgent-work/workbench/internal/business/storage/application/task"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
)

// Rendering is the use case RenderPreviewHandler delegates to.
type Rendering interface {
	RenderPreview(ctx context.Context, render applicationtask.Rendering) error
}

// RenderPreviewHandler renders one requested content. Only a busy converter
// is retried, after the lane's retry delay and within the task's deadline,
// without counting as a failed attempt; any other failure ends the task,
// leaving the next opening to ask again.
type RenderPreviewHandler struct{ app Rendering }

func NewRenderPreviewHandler(app Rendering) *RenderPreviewHandler {
	return &RenderPreviewHandler{app: app}
}

func (h *RenderPreviewHandler) Handle(ctx context.Context, _ componenttask.Task, payload *storagetaskv1.RenderPreviewTaskV1) error {
	render, err := applicationtask.RenderingOf(payload)
	if err != nil {
		return fmt.Errorf("%w: storage rendering task: %w", componenttask.ErrPermanent, err)
	}
	err = h.app.RenderPreview(ctx, render)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, application.ErrConverterBusy) && ctx.Err() == nil:
		return fmt.Errorf("%w: %w", pkgtaskqueue.ErrRetryLater, err)
	default:
		return fmt.Errorf("%w: preview %s ended without a result: %w", componenttask.ErrPermanent, render.Digest, err)
	}
}

// Previews is every use case of Storage's preview lane.
type Previews interface {
	Rendering
}

// BindPreviews binds a handler for each task of Storage's preview lane.
func BindPreviews(schemas *componenttask.SchemaRegistry, previews componenttask.Registrar, app Previews) error {
	return componenttask.Bind(schemas, previews, applicationtask.RenderPreview, NewRenderPreviewHandler(app).Handle)
}
