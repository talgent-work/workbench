// Package eventhandler reacts to Marketplace's own Domain Events: each
// handler takes one event and delegates to one use case, and the context's
// Outbox runs it after the commit that recorded the event until it succeeds.
package eventhandler

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// RemoveDeletedConnectorInstallationName names the handler's Outbox records.
const RemoveDeletedConnectorInstallationName = "marketplace.remove-deleted-connector-installation"

// DeletedConnectorInstallations removes a deleted Private Connector's
// installation by its owner.
type DeletedConnectorInstallations interface {
	RemoveDeletedConnectorInstallation(ctx context.Context, deleted domain.PrivateConnectorDeleted) error
}

// RemoveDeletedConnectorInstallation applies the Policy Remove deleted
// Connector's installation once a Private Connector's deletion committed. The
// use case reconciles the stored installation, so a repeated run changes
// nothing.
type RemoveDeletedConnectorInstallation struct {
	installations DeletedConnectorInstallations
}

func NewRemoveDeletedConnectorInstallation(installations DeletedConnectorInstallations) *RemoveDeletedConnectorInstallation {
	return &RemoveDeletedConnectorInstallation{installations: installations}
}

func (h *RemoveDeletedConnectorInstallation) Handle(ctx context.Context, deleted domain.PrivateConnectorDeleted) error {
	return h.installations.RemoveDeletedConnectorInstallation(ctx, deleted)
}
