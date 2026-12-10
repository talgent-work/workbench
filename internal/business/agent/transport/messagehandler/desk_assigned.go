package messagehandler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-jimu/components/message"

	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
)

// DeskSeatings seats a Work's execution once its Desk is seated.
type DeskSeatings interface {
	DeskAssigned(ctx context.Context, seated command.DeskSeated) error
}

// DeskAssignedHandler receives Computer's Desk Assigned.
type DeskAssignedHandler struct {
	seatings DeskSeatings
}

func NewDeskAssignedHandler(seatings DeskSeatings) *DeskAssignedHandler {
	return &DeskAssignedHandler{seatings: seatings}
}

// Handle seats the execution holding the Desk, once per message. A Desk no
// execution holds even after the use case waited for it fails for good with
// command.ErrDeskNotHeld: the execution's reconciliation finds a seated Desk
// this message missed. A message that names no Work or Desk breaks
// Computer's contract and fails for good too.
func (h *DeskAssignedHandler) Handle(ctx context.Context, msg message.Message, assigned *computerintegrationv1.DeskAssignedV1) error {
	if strings.TrimSpace(assigned.GetWorkId()) == "" || strings.TrimSpace(assigned.GetDeskId()) == "" {
		return fmt.Errorf("%w: agent: Desk Assigned names no Work or Desk", message.ErrPermanent)
	}
	seated := command.DeskSeated{Reference: msg.ID(), WorkID: assigned.GetWorkId(), DeskID: assigned.GetDeskId()}
	if at := assigned.GetOccurredAt(); at != nil {
		seated.SeatedAt = at.AsTime()
	}
	err := h.seatings.DeskAssigned(ctx, seated)
	if errors.Is(err, command.ErrDeskNotHeld) {
		return fmt.Errorf("%w: %w", message.ErrPermanent, err)
	}
	return err
}
