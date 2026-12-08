package taskhandler_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
	"github.com/talgent-work/workbench/internal/business/marketplace/transport/taskhandler"
)

// marketplace records each use case a task delegates to, failing with err.
type marketplace struct {
	calls []string
	err   error
}

func (m *marketplace) call(format string, args ...any) error {
	m.calls = append(m.calls, fmt.Sprintf(format, args...))
	return m.err
}

func (m *marketplace) ScheduleRefreshes(context.Context) error { return m.call("refresh scan") }
func (m *marketplace) RenewAuthorization(_ context.Context, id string) error {
	return m.call("renew %s", id)
}
func (m *marketplace) ScheduleStaleObservations(context.Context) error { return m.call("scope scan") }
func (m *marketplace) ObserveAccessScope(_ context.Context, id string) error {
	return m.call("observe %s", id)
}
func (m *marketplace) Execute(_ context.Context, runID string) error {
	return m.call("synchronize %q", runID)
}

// lane records what is bound to it and runs it.
type lane struct {
	*componenttask.Router
	bound []componenttask.Kind
}

func (l *lane) Register(handler componenttask.Handler) error {
	l.bound = append(l.bound, handler.Kind())
	return l.Router.Register(handler)
}

// bound is Marketplace's lane with every handler bound to app.
func bound(t *testing.T, app *marketplace) *lane {
	t.Helper()
	l := &lane{Router: componenttask.NewRouter()}
	schemas := componenttask.NewSchemaRegistry()
	require.NoError(t, taskhandler.BindMaintenance(schemas, l, taskhandler.Maintenance{Refreshes: app, Renewal: app, Scopes: app, Observations: app}))
	require.NoError(t, taskhandler.BindSynchronization(schemas, l, app))
	return l
}

// Every task Marketplace enqueues or schedules is bound, and each runs its one
// use case once with what its payload names, returning an ordinary failure
// for the lane to retry.
func TestEachMarketplaceTaskDelegatesOnce(t *testing.T) {
	require.ElementsMatch(t, []componenttask.Kind{
		marketplacetask.SynchronizeCatalog.Kind, marketplacetask.RefreshAuthorizationScan.Kind, marketplacetask.RefreshAuthorization.Kind,
		marketplacetask.ReconcileAccessScopeScan.Kind, marketplacetask.ObserveAccessScope.Kind,
	}, bound(t, &marketplace{}).bound)

	for want, build := range map[string]func() (componenttask.Task, error){
		"refresh scan": marketplacetask.NewRefreshAuthorizationScan,
		"renew auth-1": func() (componenttask.Task, error) {
			return marketplacetask.NewRefreshAuthorization("auth-1", 1, "reason")
		},
		"scope scan":        marketplacetask.NewReconcileAccessScopeScan,
		"observe auth-1":    func() (componenttask.Task, error) { return marketplacetask.NewObserveAccessScope("auth-1", "key") },
		`synchronize "run"`: func() (componenttask.Task, error) { return marketplacetask.NewSynchronizeCatalog("run") },
		`synchronize ""`:    func() (componenttask.Task, error) { return marketplacetask.NewSynchronizeCatalog("") },
	} {
		t.Run(want, func(t *testing.T) {
			queued, err := build()
			require.NoError(t, err)
			for _, cause := range []error{nil, errors.New("unavailable")} {
				app := &marketplace{err: cause}
				err := bound(t, app).Handle(context.Background(), queued)
				require.ErrorIs(t, err, cause)
				require.NotErrorIs(t, err, componenttask.ErrPermanent)
				require.Equal(t, []string{want}, app.calls)
			}
		})
	}
}

// A renewal or an observation the Provider refused for good, such as for a
// revoked authorization, ends at once; a transient refusal is retried.
func TestAProviderRefusalNoRetryChangesEndsTheTask(t *testing.T) {
	renewal, err := marketplacetask.NewRefreshAuthorization("auth-1", 1, "reason")
	require.NoError(t, err)
	observation, err := marketplacetask.NewObserveAccessScope("auth-1", "key")
	require.NoError(t, err)
	for _, queued := range []componenttask.Task{renewal, observation} {
		for retryable, permanent := range map[bool]bool{false: true, true: false} {
			app := &marketplace{err: application.NewProviderError("code", retryable, "refused", errors.New("refused"))}
			err := bound(t, app).Handle(context.Background(), queued)
			require.ErrorIs(t, err, app.err)
			require.Equal(t, permanent, errors.Is(err, componenttask.ErrPermanent), queued.Kind())
		}
	}
}

// A renewal or an observation naming no authorization can never run: it ends
// at once without delegating.
func TestATaskNamingNoAuthorizationEndsWithoutDelegating(t *testing.T) {
	app := &marketplace{}
	l := bound(t, app)
	for _, def := range []componenttask.Definition{marketplacetask.RefreshAuthorization, marketplacetask.ObserveAccessScope} {
		queued, err := componenttask.NewJSON(def, map[string]string{})
		require.NoError(t, err)
		require.ErrorIs(t, l.Handle(context.Background(), queued), componenttask.ErrPermanent, def.Kind)
	}
	require.Empty(t, app.calls)
}

// The JSON payloads these tasks were queued with before they had protobuf
// payloads, field for field.
type (
	legacyRefreshAuthorization struct {
		AuthorizationID string `json:"authorization_id"`
		Attempt         int    `json:"attempt,omitempty"`
		DeadlineUnixMS  int64  `json:"deadline_unix_ms,omitempty"`
		Reason          string `json:"reason,omitempty"`
	}
	legacyObservation struct {
		AuthorizationID string `json:"authorization_id"`
	}
	legacyScan struct{}
)

// A task queued with its earlier JSON payload, still waiting when the
// deployment that gave it a protobuf payload starts, decodes through its own
// codec into the new payload and runs as before.
func TestATaskQueuedWithItsEarlierJSONPayloadStillRuns(t *testing.T) {
	for want, tc := range map[string]struct {
		def     componenttask.Definition
		payload any
	}{
		"refresh scan":   {marketplacetask.RefreshAuthorizationScan, &legacyScan{}},
		"renew auth-1":   {marketplacetask.RefreshAuthorization, &legacyRefreshAuthorization{AuthorizationID: "auth-1", Attempt: 2, DeadlineUnixMS: 1790000000000, Reason: "proactive_poll/access_expiring"}},
		"scope scan":     {marketplacetask.ReconcileAccessScopeScan, &legacyScan{}},
		"observe auth-1": {marketplacetask.ObserveAccessScope, &legacyObservation{AuthorizationID: "auth-1"}},
	} {
		t.Run(want, func(t *testing.T) {
			queued, err := componenttask.NewJSON(tc.def, tc.payload)
			require.NoError(t, err)
			require.Equal(t, componenttask.JSONCodec, queued.PayloadCodec())
			app := &marketplace{}
			require.NoError(t, bound(t, app).Handle(context.Background(), queued))
			require.Equal(t, []string{want}, app.calls)
		})
	}

	queued, err := componenttask.NewJSON(marketplacetask.RefreshAuthorization,
		&legacyRefreshAuthorization{AuthorizationID: "auth-1", Attempt: 2, DeadlineUnixMS: 1790000000000, Reason: "proactive_poll/access_expiring"})
	require.NoError(t, err)
	decoded := &marketplacetaskv1.RefreshAuthorizationTaskV1{}
	require.NoError(t, componenttask.DecodePayload(queued, decoded))
	require.True(t, proto.Equal(&marketplacetaskv1.RefreshAuthorizationTaskV1{
		AuthorizationId: "auth-1", Attempt: 2, DeadlineUnixMs: 1790000000000, Reason: "proactive_poll/access_expiring",
	}, decoded), "every earlier field decodes: %v", decoded)
}
