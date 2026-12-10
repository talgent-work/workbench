package messagehandler

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-jimu/components/message"

	accountintegrationv1 "github.com/talgent-work/contracts/gen/go/account/integration/v1"
)

// RemovedApplications closes the Works of an Application Account removed.
type RemovedApplications interface {
	ApplicationRemoved(ctx context.Context, messageID, applicationID string) error
}

// ApplicationRemovedHandler receives Account's Application Removed. The
// message only names the Application: the Works still unclosed when it is
// handled are closed, so a repeated message queues nothing twice.
type ApplicationRemovedHandler struct {
	removals RemovedApplications
}

func NewApplicationRemovedHandler(removals RemovedApplications) *ApplicationRemovedHandler {
	return &ApplicationRemovedHandler{removals: removals}
}

// Handle closes the Application's unclosed Works. A message that names no
// Application breaks Account's contract and fails for good.
func (h *ApplicationRemovedHandler) Handle(ctx context.Context, msg message.Message, removed *accountintegrationv1.ApplicationRemovedV1) error {
	if strings.TrimSpace(removed.GetApplicationId()) == "" {
		return fmt.Errorf("%w: agent: Application Removed names no Application", message.ErrPermanent)
	}
	return h.removals.ApplicationRemoved(ctx, msg.ID(), removed.GetApplicationId())
}
