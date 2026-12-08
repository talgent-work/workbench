package taskhandler_test

import (
	"context"
	"errors"
	"testing"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/storage/application"
	applicationtask "github.com/talgent-work/workbench/internal/business/storage/application/task"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
	"github.com/talgent-work/workbench/internal/business/storage/transport/taskhandler"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
)

// storage records each use case a task delegates to, failing with err.
type storage struct {
	removals   []applicationtask.ContentRemoval
	renderings []applicationtask.Rendering
	runs       []string
	err        error
}

func (s *storage) RemoveReclaimedContent(_ context.Context, removal applicationtask.ContentRemoval) error {
	s.removals = append(s.removals, removal)
	return s.err
}

func (s *storage) RenderPreview(_ context.Context, render applicationtask.Rendering) error {
	s.renderings = append(s.renderings, render)
	return s.err
}

func (s *storage) RepairMappedView(context.Context) error {
	s.runs = append(s.runs, "repair")
	return s.err
}

func (s *storage) LapsePreviewCopies(context.Context) error {
	s.runs = append(s.runs, "lapse")
	return s.err
}

// lane records what is bound to it and runs it.
type lane struct {
	*componenttask.Router
	bound []componenttask.Kind
}

func newLane() *lane { return &lane{Router: componenttask.NewRouter()} }

func (l *lane) Register(handler componenttask.Handler) error {
	l.bound = append(l.bound, handler.Kind())
	return l.Router.Register(handler)
}

// lanes are Storage's two lanes with every handler bound.
func lanes(t *testing.T, app *storage) (previews, maintenance *lane) {
	t.Helper()
	previews, maintenance = newLane(), newLane()
	require.NoError(t, taskhandler.BindPreviews(componenttask.NewSchemaRegistry(), previews, app))
	require.NoError(t, taskhandler.BindMaintenance(componenttask.NewSchemaRegistry(), maintenance, app))
	return previews, maintenance
}

func home(t *testing.T) domain.DirectoryID {
	t.Helper()
	owner, err := domain.NewDirectoryOwner([]domain.OwnerFact{{Condition: domain.WorkCondition, Value: "work-1"}})
	require.NoError(t, err)
	id, err := domain.NewDirectoryID(owner, "home")
	require.NoError(t, err)
	return id
}

func attempt(retried int) context.Context {
	return componenttask.ContextWithExecutionInfo(context.Background(), componenttask.NewExecutionInfo(
		componenttask.WithExecutionTaskID("removal"), componenttask.WithExecutionRetryCount(retried), componenttask.WithExecutionMaxRetry(applicationtask.RemovalRetries)))
}

// Every task Storage enqueues or schedules is bound to its own lane.
func TestEveryStorageTaskIsBoundToItsLane(t *testing.T) {
	previews, maintenance := lanes(t, &storage{})
	require.Equal(t, []componenttask.Kind{applicationtask.RenderPreview.Kind}, previews.bound)
	require.ElementsMatch(t, []componenttask.Kind{applicationtask.RemoveReclaimedContent.Kind, applicationtask.LapsePreviewCopies.Kind, applicationtask.RepairMappedView.Kind}, maintenance.bound)
}

// A removal runs its use case once for the Directory it names. A Directory a
// publication still holds is retried later without counting, until the last
// attempt, which ends the removal with its cause like any other failure.
func TestAContentRemovalIsRetriedWhileAPublicationHoldsItsDirectory(t *testing.T) {
	removal, err := applicationtask.NewRemoveReclaimedContent(applicationtask.ContentRemoval{Directory: home(t)}, "key")
	require.NoError(t, err)
	for name, cause := range map[string]error{
		"removed":   nil,
		"failing":   errors.New("disk unavailable"),
		"published": application.ErrPublicationInProgress,
	} {
		t.Run(name, func(t *testing.T) {
			app := &storage{err: cause}
			_, maintenance := lanes(t, app)

			err := maintenance.Handle(attempt(applicationtask.RemovalRetries-1), removal)
			require.ErrorIs(t, err, cause)
			require.Equal(t, errors.Is(cause, application.ErrPublicationInProgress), errors.Is(err, pkgtaskqueue.ErrRetryLater))
			require.Equal(t, []applicationtask.ContentRemoval{{Directory: home(t)}}, app.removals, "one delegation")

			err = maintenance.Handle(attempt(applicationtask.RemovalRetries), removal)
			require.ErrorIs(t, err, cause)
			require.NotErrorIs(t, err, pkgtaskqueue.ErrRetryLater, "the last attempt ends the removal")
			require.NotErrorIs(t, err, componenttask.ErrPermanent)
		})
	}
}

// A rendering runs its use case once for the content it names. Only a busy
// converter is retried later; any other failure ends the rendering at once.
func TestOnlyABusyConverterRetriesARendering(t *testing.T) {
	render := applicationtask.Rendering{Directory: home(t), Name: "report.docx", Digest: "sha256:abc"}
	queued, err := applicationtask.NewRenderPreview(render)
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		cause     error
		later     bool
		permanent bool
	}{
		"rendered": {},
		"busy":     {cause: application.ErrConverterBusy, later: true},
		"failed":   {cause: errors.New("converter crashed"), permanent: true},
	} {
		t.Run(name, func(t *testing.T) {
			app := &storage{err: tc.cause}
			previews, _ := lanes(t, app)
			err := previews.Handle(context.Background(), queued)
			require.ErrorIs(t, err, tc.cause)
			require.Equal(t, tc.later, errors.Is(err, pkgtaskqueue.ErrRetryLater))
			require.Equal(t, tc.permanent, errors.Is(err, componenttask.ErrPermanent))
			require.Equal(t, []applicationtask.Rendering{render}, app.renderings)
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	previews, _ := lanes(t, &storage{err: application.ErrConverterBusy})
	require.ErrorIs(t, previews.Handle(ctx, queued), componenttask.ErrPermanent, "a busy converter past the task's deadline ends it")
}

// A task naming no valid Directory can never run, so it ends at once without
// delegating.
func TestATaskNamingNoDirectoryEndsWithoutDelegating(t *testing.T) {
	app := &storage{}
	previews, maintenance := lanes(t, app)
	for _, tc := range []struct {
		lane *lane
		def  componenttask.Definition
	}{{maintenance, applicationtask.RemoveReclaimedContent}, {previews, applicationtask.RenderPreview}} {
		queued, err := componenttask.New(tc.def, nil, componenttask.WithPayloadCodec(componenttask.ProtoCodec))
		require.NoError(t, err)
		require.ErrorIs(t, tc.lane.Handle(context.Background(), queued), componenttask.ErrPermanent)
	}
	require.Empty(t, app.removals)
	require.Empty(t, app.renderings)
}

// The periodic tasks run their use case once; a failed run is an ordinary
// failure, replaced by the next.
func TestPeriodicMaintenanceRunsItsUseCaseOnce(t *testing.T) {
	app := &storage{}
	_, maintenance := lanes(t, app)
	lapse, err := applicationtask.NewLapsePreviewCopies()
	require.NoError(t, err)
	repair, err := applicationtask.NewRepairMappedView()
	require.NoError(t, err)
	require.NoError(t, maintenance.Handle(context.Background(), lapse))
	require.NoError(t, maintenance.Handle(context.Background(), repair))
	require.Equal(t, []string{"lapse", "repair"}, app.runs)

	app.err = errors.New("view unavailable")
	err = maintenance.Handle(context.Background(), repair)
	require.ErrorIs(t, err, app.err)
	require.NotErrorIs(t, err, componenttask.ErrPermanent)
}
