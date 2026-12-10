package marketplace

import (
	"log/slog"

	"github.com/go-jimu/components/event/outbox"

	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/eventhandler"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
)

// bindEventHandlers binds each reaction to Marketplace's own Domain Events to
// its Outbox under a stable name, so the Relay runs it after the commit that
// recorded the event until it succeeds.
func bindEventHandlers(ob *outbox.Outbox, app *application.Application, logger *slog.Logger) error {
	removal := eventhandler.NewRemoveDeletedConnectorInstallation(app)
	name := eventhandler.RemoveDeletedConnectorInstallationName
	return outbox.Bind(ob, name, removal.Handle, eventbus.Logged(logger, name))
}
