package task

import (
	"context"
	"testing"
	"time"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"

	storagetaskv1 "github.com/talgent-work/workbench/gen/storage/task/v1"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

type recordedEnqueue struct {
	task    componenttask.Task
	options componenttask.EnqueueOptions
}

func (r *recordedEnqueue) Enqueue(_ context.Context, task componenttask.Task, options ...componenttask.EnqueueOption) error {
	r.task, r.options = task, componenttask.NewEnqueueOptions(options...)
	return nil
}

func home(t *testing.T) domain.DirectoryID {
	t.Helper()
	owner, err := domain.NewDirectoryOwner([]domain.OwnerFact{{Condition: domain.WorkCondition, Value: "work-1"}})
	require.NoError(t, err)
	id, err := domain.NewDirectoryID(owner, "home")
	require.NoError(t, err)
	return id
}

// A removal is keyed by its Directory, retried at most RemovalRetries times
// and, however long a publication holds the Directory, never past its
// deadline; its payload names the Directory it removes.
func TestAContentRemovalIsBoundedByACeilingAndADeadline(t *testing.T) {
	queue := &recordedEnqueue{}
	before := time.Now()
	require.NoError(t, RequestContentRemoval(context.Background(), queue, ContentRemoval{Directory: home(t)}, "key"))
	require.Equal(t, RemoveReclaimedContent.Kind, queue.task.Kind())
	require.Equal(t, MaintenanceQueue, queue.task.Queue())
	require.Equal(t, "storage.directory.remove-reclaimed-content.v1:key", queue.task.ID())
	retries, set := queue.options.MaxRetry()
	require.True(t, set)
	require.Equal(t, RemovalRetries, retries)
	require.Equal(t, removalAttempt, queue.options.Timeout())
	require.WithinDuration(t, before.Add(RemovalDeadline), queue.options.Deadline(), time.Second)

	payload := &storagetaskv1.RemoveReclaimedContentTaskV1{}
	require.NoError(t, componenttask.DecodeProto(queue.task, payload))
	removal, err := ContentRemovalOf(payload)
	require.NoError(t, err)
	require.Equal(t, ContentRemoval{Directory: home(t)}, removal)
	_, err = ContentRemovalOf(&storagetaskv1.RemoveReclaimedContentTaskV1{})
	require.Error(t, err, "a payload naming no Directory names none")
}

// A rendering is keyed by its content digest and bounded by its policy; its
// payload names the content's position.
func TestARenderingIsKeyedByItsContent(t *testing.T) {
	queue := &recordedEnqueue{}
	now := time.Now()
	render := Rendering{Directory: home(t), Name: "report.docx", Digest: "sha256:abc"}
	require.NoError(t, RequestRendering(context.Background(), queue, render, RenderingPolicy{Attempt: time.Minute, Deadline: 90 * time.Second}, now))
	require.Equal(t, RenderPreview.Kind, queue.task.Kind())
	require.Equal(t, Queue, queue.task.Queue())
	require.Equal(t, "sha256:abc", queue.task.ID())
	require.Equal(t, time.Minute, queue.options.Timeout())
	require.Equal(t, now.Add(90*time.Second), queue.options.Deadline())
	retries, _ := queue.options.MaxRetry()
	require.Equal(t, busyRetries, retries)

	payload := &storagetaskv1.RenderPreviewTaskV1{}
	require.NoError(t, componenttask.DecodeProto(queue.task, payload))
	decoded, err := RenderingOf(payload)
	require.NoError(t, err)
	require.Equal(t, render, decoded)
}

// The periodic maintenance tasks carry their generated payloads on the
// maintenance lane, with no fixed ID.
func TestPeriodicMaintenanceTasksCarryTheirKinds(t *testing.T) {
	lapse, err := NewLapsePreviewCopies()
	require.NoError(t, err)
	require.Equal(t, LapsePreviewCopies.Kind, lapse.Kind())
	require.NoError(t, componenttask.DecodeProto(lapse, &storagetaskv1.LapsePreviewCopiesTaskV1{}))
	repair, err := NewRepairMappedView()
	require.NoError(t, err)
	require.Equal(t, RepairMappedView.Kind, repair.Kind())
	require.NoError(t, componenttask.DecodeProto(repair, &storagetaskv1.RepairMappedViewTaskV1{}))
	for _, task := range []componenttask.Task{lapse, repair} {
		require.Equal(t, MaintenanceQueue, task.Queue())
		require.Empty(t, task.ID())
	}
}
