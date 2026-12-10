package task

import (
	"strings"

	componenttask "github.com/go-jimu/components/task"

	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
)

// MaintenanceQueue is the lane Marketplace renews credentials and observes
// access scopes on.
const MaintenanceQueue = "scm-maintenance"

var (
	// RefreshAuthorizationScan schedules the renewal of every Active
	// authorization whose credential expires soon.
	RefreshAuthorizationScan = componenttask.Definition{Kind: "marketplace.github_authorization_refresh_scan.v1", Queue: MaintenanceQueue}
	// RefreshAuthorization renews one authorization's credential.
	RefreshAuthorization = componenttask.Definition{Kind: "marketplace.github_authorization_refresh.v1", Queue: MaintenanceQueue}
	// ReconcileAccessScopeScan schedules the observation of every Active
	// authorization whose access scope is stale.
	ReconcileAccessScopeScan = componenttask.Definition{Kind: "marketplace.provider_access_scope_reconcile_scan.v1", Queue: MaintenanceQueue}
	// ObserveAccessScope replaces one authorization's access scope with a
	// live observation.
	ObserveAccessScope = componenttask.Definition{Kind: "marketplace.provider_access_scope_observe.v1", Queue: MaintenanceQueue}
)

// NewRefreshAuthorizationScan builds the scan for credentials to renew.
func NewRefreshAuthorizationScan() (componenttask.Task, error) {
	return componenttask.NewProto(RefreshAuthorizationScan, &marketplacetaskv1.RefreshAuthorizationScanTaskV1{})
}

// NewRefreshAuthorization builds the renewal of one authorization whose
// credential expires at deadlineUnixMS, scheduled for reason. A renewal
// naming no authorization is refused.
func NewRefreshAuthorization(authorizationID string, deadlineUnixMS int64, reason string) (componenttask.Task, error) {
	if strings.TrimSpace(authorizationID) == "" {
		return componenttask.Task{}, componenttask.ErrNilPayload
	}
	return componenttask.NewProto(RefreshAuthorization, &marketplacetaskv1.RefreshAuthorizationTaskV1{
		AuthorizationId: authorizationID, DeadlineUnixMs: deadlineUnixMS, Reason: reason,
	})
}

// NewReconcileAccessScopeScan builds the scan for stale access scopes.
func NewReconcileAccessScopeScan() (componenttask.Task, error) {
	return componenttask.NewProto(ReconcileAccessScopeScan, &marketplacetaskv1.ReconcileAccessScopeScanTaskV1{})
}

// NewObserveAccessScope builds the observation of one authorization's access
// scope under the provider identity id, which groups the requests that share
// it into one task. An observation naming no authorization is refused.
func NewObserveAccessScope(authorizationID, id string) (componenttask.Task, error) {
	if strings.TrimSpace(authorizationID) == "" {
		return componenttask.Task{}, componenttask.ErrNilPayload
	}
	return componenttask.NewProto(ObserveAccessScope, &marketplacetaskv1.ObserveAccessScopeTaskV1{AuthorizationId: authorizationID},
		componenttask.WithID(id))
}
