package computer

import (
	"log/slog"

	"github.com/go-jimu/components/event/outbox"

	"github.com/talgent-work/workbench/internal/business/computer/application"
	"github.com/talgent-work/workbench/internal/business/computer/application/eventhandler"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
)

// bindEventHandlers binds each reaction to Computer's own Domain Events to
// its Outbox under a stable name, so the Relay runs it after the commit that
// recorded the event until it succeeds.
func bindEventHandlers(ob *outbox.Outbox, app *application.Application, logger *slog.Logger) error {
	vacate := eventhandler.NewVacateRemovedDesks(app)
	name := eventhandler.VacateRemovedDesksName
	return outbox.Bind(ob, name, vacate.Handle, eventbus.Logged(logger, name))
}
