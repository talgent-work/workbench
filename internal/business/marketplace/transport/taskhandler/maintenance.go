package taskhandler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	componenttask "github.com/go-jimu/components/task"

	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
)

// RefreshScan is the use case RefreshAuthorizationScanHandler delegates to.
type RefreshScan interface {
	ScheduleRefreshes(ctx context.Context) error
}

// RefreshAuthorizationScanHandler schedules the renewal of the credentials
// that expire soon; a failed scan is replaced by the next.
type RefreshAuthorizationScanHandler struct{ scan RefreshScan }

func (h RefreshAuthorizationScanHandler) Handle(ctx context.Context, _ componenttask.Task, _ *marketplacetaskv1.RefreshAuthorizationScanTaskV1) error {
	return h.scan.ScheduleRefreshes(ctx)
}

// AuthorizationRenewal is the use case RefreshAuthorizationHandler delegates
// to.
type AuthorizationRenewal interface {
	RenewAuthorization(ctx context.Context, authorizationID string) error
}

// RefreshAuthorizationHandler renews one authorization's credential.
type RefreshAuthorizationHandler struct{ renewal AuthorizationRenewal }

func (h RefreshAuthorizationHandler) Handle(ctx context.Context, _ componenttask.Task, payload *marketplacetaskv1.RefreshAuthorizationTaskV1) error {
	if strings.TrimSpace(payload.GetAuthorizationId()) == "" {
		return fmt.Errorf("%w: authorization renewal names no authorization", componenttask.ErrPermanent)
	}
	return disposition(h.renewal.RenewAuthorization(ctx, payload.GetAuthorizationId()))
}

// ScopeReconciliation is the use case ReconcileAccessScopeScanHandler
// delegates to.
type ScopeReconciliation interface {
	ScheduleStaleObservations(ctx context.Context) error
}

// ReconcileAccessScopeScanHandler schedules the observation of the stale
// access scopes; a failed scan is replaced by the next.
type ReconcileAccessScopeScanHandler struct{ scan ScopeReconciliation }

func (h ReconcileAccessScopeScanHandler) Handle(ctx context.Context, _ componenttask.Task, _ *marketplacetaskv1.ReconcileAccessScopeScanTaskV1) error {
	return h.scan.ScheduleStaleObservations(ctx)
}

// ScopeObservation is the use case ObserveAccessScopeHandler delegates to.
type ScopeObservation interface {
	ObserveAccessScope(ctx context.Context, authorizationID string) error
}

// ObserveAccessScopeHandler replaces one authorization's access scope with a
// live observation.
type ObserveAccessScopeHandler struct{ observation ScopeObservation }

func (h ObserveAccessScopeHandler) Handle(ctx context.Context, _ componenttask.Task, payload *marketplacetaskv1.ObserveAccessScopeTaskV1) error {
	if strings.TrimSpace(payload.GetAuthorizationId()) == "" {
		return fmt.Errorf("%w: access scope observation names no authorization", componenttask.ErrPermanent)
	}
	return disposition(h.observation.ObserveAccessScope(ctx, payload.GetAuthorizationId()))
}

// disposition ends at once a task whose Provider refused it in a way no
// retry changes, such as a revoked authorization; any other failure is
// retried.
func disposition(err error) error {
	var provider *application.ProviderError
	if errors.As(err, &provider) && !provider.Retryable {
		return fmt.Errorf("%w: %w", componenttask.ErrPermanent, err)
	}
	return err
}

// Maintenance is every use case of Marketplace's maintenance tasks.
type Maintenance struct {
	Refreshes    RefreshScan
	Renewal      AuthorizationRenewal
	Scopes       ScopeReconciliation
	Observations ScopeObservation
}

// BindMaintenance binds a handler for each of Marketplace's maintenance
// tasks to its lane.
func BindMaintenance(schemas *componenttask.SchemaRegistry, lane componenttask.Registrar, app Maintenance) error {
	return errors.Join(
		componenttask.Bind(schemas, lane, marketplacetask.RefreshAuthorizationScan, RefreshAuthorizationScanHandler{app.Refreshes}.Handle),
		componenttask.Bind(schemas, lane, marketplacetask.RefreshAuthorization, RefreshAuthorizationHandler{app.Renewal}.Handle),
		componenttask.Bind(schemas, lane, marketplacetask.ReconcileAccessScopeScan, ReconcileAccessScopeScanHandler{app.Scopes}.Handle),
		componenttask.Bind(schemas, lane, marketplacetask.ObserveAccessScope, ObserveAccessScopeHandler{app.Observations}.Handle),
	)
}
