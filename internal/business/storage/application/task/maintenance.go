package task

import (
	"context"
	"time"

	componenttask "github.com/go-jimu/components/task"

	storagetaskv1 "github.com/talgent-work/workbench/gen/storage/task/v1"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

// MaintenanceQueue is the lane Storage removes reclaimed content and lapsed
// Preview Copies and repairs the Mapped View on, apart from the renderings
// that hold the preview lane.
const MaintenanceQueue = "storage-maintenance"

var (
	// RemoveReclaimedContent removes one reclaimed Directory's content.
	RemoveReclaimedContent = componenttask.Definition{Kind: "storage.directory.remove-reclaimed-content.v1", Queue: MaintenanceQueue}
	// LapsePreviewCopies removes lapsed Preview Copies and recorded failures.
	LapsePreviewCopies = componenttask.Definition{Kind: "storage.preview.lapse.v1", Queue: MaintenanceQueue}
	// RepairMappedView repairs the Mapped View.
	RepairMappedView = componenttask.Definition{Kind: "storage.mapped-view.repair.v1", Queue: MaintenanceQueue}
)

// ContentRemoval names the reclaimed Directory whose content goes.
type ContentRemoval struct {
	Directory domain.DirectoryID
}

// removalAttempt bounds one removal of a Directory's content.
const removalAttempt = 30 * time.Minute

// RemovalRetries bounds the failed attempts of one removal: with the
// maintenance lane's delays, about two hours.
const RemovalRetries = 25

// RemovalDeadline bounds one removal however long publications copying from
// its Directory hold it, which do not count as failed attempts. Once it
// passes, each attempt fails at once until RemovalRetries are exhausted.
const RemovalDeadline = 6 * time.Hour

// NewRemoveReclaimedContent builds the removal, keyed by key, the
// Directory's owner and name.
func NewRemoveReclaimedContent(removal ContentRemoval, key string) (componenttask.Task, error) {
	return componenttask.NewProto(RemoveReclaimedContent, &storagetaskv1.RemoveReclaimedContentTaskV1{Directory: directoryMessage(removal.Directory)},
		componenttask.WithID(string(RemoveReclaimedContent.Kind)+":"+key))
}

// RequestContentRemoval enqueues the removal keyed by the Directory's owner
// and name, so a repeated reclamation is absorbed by the queued removal. It
// retries until the content is removed, at most RemovalRetries times and
// not past RemovalDeadline; a removal that ends unremoved is a reclamation
// failure, logged as an error by the lane. A later reclamation of the Work
// queues it again.
func RequestContentRemoval(ctx context.Context, enqueuer componenttask.Enqueuer, removal ContentRemoval, key string) error {
	queued, err := NewRemoveReclaimedContent(removal, key)
	if err != nil {
		return err
	}
	options := []componenttask.EnqueueOption{componenttask.WithMaxRetry(RemovalRetries), componenttask.WithTimeout(removalAttempt), componenttask.WithDeadline(time.Now().Add(RemovalDeadline))}
	if err := componenttask.NewEnqueueOptions(options...).Validate(); err != nil {
		return err
	}
	return enqueuer.Enqueue(ctx, queued, options...)
}

// ContentRemovalOf is the removal a queued task asks for; a payload naming no
// valid Directory never names one.
func ContentRemovalOf(payload *storagetaskv1.RemoveReclaimedContentTaskV1) (ContentRemoval, error) {
	directory, err := directoryID(payload.GetDirectory())
	return ContentRemoval{Directory: directory}, err
}

// NewLapsePreviewCopies builds the removal of lapsed Preview Copies.
func NewLapsePreviewCopies() (componenttask.Task, error) {
	return componenttask.NewProto(LapsePreviewCopies, &storagetaskv1.LapsePreviewCopiesTaskV1{})
}

// NewRepairMappedView builds the repair of the Mapped View.
func NewRepairMappedView() (componenttask.Task, error) {
	return componenttask.NewProto(RepairMappedView, &storagetaskv1.RepairMappedViewTaskV1{})
}
