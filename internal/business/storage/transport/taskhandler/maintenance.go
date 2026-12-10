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

// ContentRemoval is the use case RemoveReclaimedContentHandler delegates to.
type ContentRemoval interface {
	RemoveReclaimedContent(ctx context.Context, removal applicationtask.ContentRemoval) error
}

// RemoveReclaimedContentHandler removes one reclaimed Directory's content.
// A publication still copying from it retries the removal after the lane's
// retry delay without counting as a failure; any other failure retries too,
// within the removal's ceiling and deadline. The last attempt's failure ends
// the reclamation of that Directory's content, which the lane logs as an
// error naming the task, keyed by the Directory.
type RemoveReclaimedContentHandler struct{ app ContentRemoval }

func NewRemoveReclaimedContentHandler(app ContentRemoval) *RemoveReclaimedContentHandler {
	return &RemoveReclaimedContentHandler{app: app}
}

func (h *RemoveReclaimedContentHandler) Handle(ctx context.Context, _ componenttask.Task, payload *storagetaskv1.RemoveReclaimedContentTaskV1) error {
	removal, err := applicationtask.ContentRemovalOf(payload)
	if err != nil {
		return fmt.Errorf("%w: storage content removal task: %w", componenttask.ErrPermanent, err)
	}
	err = h.app.RemoveReclaimedContent(ctx, removal)
	if errors.Is(err, application.ErrPublicationInProgress) && !pkgtaskqueue.LastAttempt(ctx) {
		return fmt.Errorf("%w: %w", pkgtaskqueue.ErrRetryLater, err)
	}
	return err
}

// MappedViewRepair is the use case RepairMappedViewHandler delegates to.
type MappedViewRepair interface {
	RepairMappedView(ctx context.Context) error
}

// RepairMappedViewHandler repairs the Mapped View; a failed run is replaced
// by the next hour's.
type RepairMappedViewHandler struct{ app MappedViewRepair }

func NewRepairMappedViewHandler(app MappedViewRepair) *RepairMappedViewHandler {
	return &RepairMappedViewHandler{app: app}
}

func (h *RepairMappedViewHandler) Handle(ctx context.Context, _ componenttask.Task, _ *storagetaskv1.RepairMappedViewTaskV1) error {
	return h.app.RepairMappedView(ctx)
}

// PreviewLapse is the use case LapsePreviewCopiesHandler delegates to.
type PreviewLapse interface {
	LapsePreviewCopies(ctx context.Context) error
}

// LapsePreviewCopiesHandler removes lapsed Preview Copies; a failed run is
// replaced by the next hour's.
type LapsePreviewCopiesHandler struct{ app PreviewLapse }

func NewLapsePreviewCopiesHandler(app PreviewLapse) *LapsePreviewCopiesHandler {
	return &LapsePreviewCopiesHandler{app: app}
}

func (h *LapsePreviewCopiesHandler) Handle(ctx context.Context, _ componenttask.Task, _ *storagetaskv1.LapsePreviewCopiesTaskV1) error {
	return h.app.LapsePreviewCopies(ctx)
}

// Maintenance is every use case of Storage's maintenance lane.
type Maintenance interface {
	ContentRemoval
	MappedViewRepair
	PreviewLapse
}

// BindMaintenance binds a handler for each task of Storage's maintenance
// lane.
func BindMaintenance(schemas *componenttask.SchemaRegistry, maintenance componenttask.Registrar, app Maintenance) error {
	return errors.Join(
		componenttask.Bind(schemas, maintenance, applicationtask.RemoveReclaimedContent, NewRemoveReclaimedContentHandler(app).Handle),
		componenttask.Bind(schemas, maintenance, applicationtask.LapsePreviewCopies, NewLapsePreviewCopiesHandler(app).Handle),
		componenttask.Bind(schemas, maintenance, applicationtask.RepairMappedView, NewRepairMappedViewHandler(app).Handle),
	)
}
