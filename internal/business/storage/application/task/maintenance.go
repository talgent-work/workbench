package task

import (
	"context"
	"time"

	componenttask "github.com/go-jimu/components/task"
	"google.golang.org/protobuf/proto"

	storagetaskv1 "github.com/talgent-work/workbench/gen/storage/task/v1"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

// MaintenanceQueue is the lane Storage removes reclaimed content and lapsed
// Preview Copies and repairs the Mapped View on, apart from the renderings
// that hold the preview lane.
const MaintenanceQueue = "storage-maintenance"

const (
	RemoveReclaimedContentType componenttask.Kind = "storage.directory.remove-reclaimed-content.v1"
	LapsePreviewCopiesType     componenttask.Kind = "storage.preview.lapse.v1"
	RepairMappedViewType       componenttask.Kind = "storage.mapped-view.repair.v1"
)

// RemoveReclaimedContent names the reclaimed Directory whose content goes.
type RemoveReclaimedContent struct {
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

// RequestContentRemoval enqueues the removal keyed by the Directory's owner
// and name, so a repeated reclamation is absorbed by the queued removal. It
// retries until the content is removed, at most RemovalRetries times and
// not past RemovalDeadline; a removal that ends unremoved is a reclamation
// failure its processor logs. A later reclamation of the Work queues it
// again.
func RequestContentRemoval(ctx context.Context, enqueuer componenttask.Enqueuer, removal RemoveReclaimedContent, key string) error {
	payload, err := proto.Marshal(&storagetaskv1.RemoveReclaimedContentTaskV1{Directory: directoryMessage(removal.Directory)})
	if err != nil {
		return err
	}
	queued, err := componenttask.New(componenttask.Definition{Kind: RemoveReclaimedContentType, Queue: MaintenanceQueue}, payload,
		componenttask.WithID(string(RemoveReclaimedContentType)+":"+key))
	if err != nil {
		return err
	}
	options := []componenttask.EnqueueOption{componenttask.WithMaxRetry(RemovalRetries), componenttask.WithTimeout(removalAttempt), componenttask.WithDeadline(time.Now().Add(RemovalDeadline))}
	if err := componenttask.NewEnqueueOptions(options...).Validate(); err != nil {
		return err
	}
	return enqueuer.Enqueue(ctx, queued, options...)
}

// ParseRemoveReclaimedContent reads a queued removal.
func ParseRemoveReclaimedContent(payload []byte) (RemoveReclaimedContent, error) {
	message := &storagetaskv1.RemoveReclaimedContentTaskV1{}
	if err := proto.Unmarshal(payload, message); err != nil {
		return RemoveReclaimedContent{}, err
	}
	directory, err := directoryID(message.GetDirectory())
	return RemoveReclaimedContent{Directory: directory}, err
}

// LapseInterval is how often lapsed Preview Copies are removed.
const LapseInterval = time.Hour

// NewLapsePreviewCopies is the periodic task removing lapsed Preview Copies
// and recorded failures every hour on the hour, UTC. Every replica's
// scheduler fires it; uniqueness keeps one run per hour, and a failed run is
// replaced by the next.
func NewLapsePreviewCopies() (componenttask.Periodic, error) {
	schedule, err := componenttask.CronSchedule("0 * * * *", componenttask.WithLocation("UTC"))
	if err != nil {
		return componenttask.Periodic{}, err
	}
	payload, err := proto.Marshal(&storagetaskv1.LapsePreviewCopiesTaskV1{})
	if err != nil {
		return componenttask.Periodic{}, err
	}
	queued, err := componenttask.New(componenttask.Definition{Kind: LapsePreviewCopiesType, Queue: MaintenanceQueue}, payload)
	if err != nil {
		return componenttask.Periodic{}, err
	}
	return componenttask.NewPeriodic(string(LapsePreviewCopiesType), schedule, queued,
		componenttask.WithMaxRetry(0), componenttask.WithTimeout(LapseInterval), componenttask.WithUnique(LapseInterval*9/10))
}

// RepairInterval is how often the Mapped View is repaired.
const RepairInterval = time.Hour

// NewRepairMappedView is the periodic task repairing the Mapped View every
// hour at half past, UTC, apart from the lapse on the hour. Every replica's
// scheduler fires it; uniqueness keeps one run per hour, and a failed run is
// replaced by the next.
func NewRepairMappedView() (componenttask.Periodic, error) {
	schedule, err := componenttask.CronSchedule("30 * * * *", componenttask.WithLocation("UTC"))
	if err != nil {
		return componenttask.Periodic{}, err
	}
	payload, err := proto.Marshal(&storagetaskv1.RepairMappedViewTaskV1{})
	if err != nil {
		return componenttask.Periodic{}, err
	}
	queued, err := componenttask.New(componenttask.Definition{Kind: RepairMappedViewType, Queue: MaintenanceQueue}, payload)
	if err != nil {
		return componenttask.Periodic{}, err
	}
	return componenttask.NewPeriodic(string(RepairMappedViewType), schedule, queued,
		componenttask.WithMaxRetry(0), componenttask.WithTimeout(RepairInterval), componenttask.WithUnique(RepairInterval*9/10))
}
