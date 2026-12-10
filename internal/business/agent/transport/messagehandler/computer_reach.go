package messagehandler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-jimu/components/message"

	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// Each of Computer's messages about a Managed Computer's reach only names the
// Computer: the Works on it take the Presence or removal Computer holds when
// the message is handled, so a repeated or reordered message changes nothing.
// A Computer that Computer no longer knows has nothing left to apply: its
// message fails for good.

// ComputerPresence applies a Managed Computer's current Presence to the Works
// on it.
type ComputerPresence interface {
	PresenceChanged(ctx context.Context, messageID, computerID string) error
}

// ComputerReturns applies a Managed Computer's return of reach: its current
// Presence, its reconciliation and the Resumes its unreachability refused.
type ComputerReturns interface {
	Returned(ctx context.Context, messageID, computerID string) error
}

// ComputerRemovals loses the execution environment of every Work on a
// removed Managed Computer.
type ComputerRemovals interface {
	ComputerRemoved(ctx context.Context, messageID, computerID string) error
}

// ComputerBecameUnreachableHandler receives Computer Became Unreachable.
type ComputerBecameUnreachableHandler struct{ presence ComputerPresence }

func NewComputerBecameUnreachableHandler(presence ComputerPresence) *ComputerBecameUnreachableHandler {
	return &ComputerBecameUnreachableHandler{presence: presence}
}

// Handle records the Disconnection of the Works on the Computer.
func (h *ComputerBecameUnreachableHandler) Handle(ctx context.Context, msg message.Message, lost *computerintegrationv1.ComputerBecameUnreachableV1) error {
	if err := namesComputer(lost.GetComputerId()); err != nil {
		return err
	}
	return unusable(h.presence.PresenceChanged(ctx, msg.ID(), lost.GetComputerId()))
}

// ComputerBecameReachableHandler receives Computer Became Reachable.
type ComputerBecameReachableHandler struct{ returns ComputerReturns }

func NewComputerBecameReachableHandler(returns ComputerReturns) *ComputerBecameReachableHandler {
	return &ComputerBecameReachableHandler{returns: returns}
}

// Handle ends the Disconnection of the Works on the Computer, reconciles it
// and retries the Resumes they are owed.
func (h *ComputerBecameReachableHandler) Handle(ctx context.Context, msg message.Message, back *computerintegrationv1.ComputerBecameReachableV1) error {
	if err := namesComputer(back.GetComputerId()); err != nil {
		return err
	}
	return unusable(h.returns.Returned(ctx, msg.ID(), back.GetComputerId()))
}

// ComputerRemovedHandler receives Computer Removed.
type ComputerRemovedHandler struct{ removals ComputerRemovals }

func NewComputerRemovedHandler(removals ComputerRemovals) *ComputerRemovedHandler {
	return &ComputerRemovedHandler{removals: removals}
}

// Handle loses the execution environments of the Works on the Computer.
func (h *ComputerRemovedHandler) Handle(ctx context.Context, msg message.Message, removed *computerintegrationv1.ComputerRemovedV1) error {
	if err := namesComputer(removed.GetComputerId()); err != nil {
		return err
	}
	return unusable(h.removals.ComputerRemoved(ctx, msg.ID(), removed.GetComputerId()))
}

// namesComputer refuses for good a message that breaks Computer's contract by
// naming no Computer.
func namesComputer(computerID string) error {
	if strings.TrimSpace(computerID) == "" {
		return fmt.Errorf("%w: agent: a reach message names no Computer", message.ErrPermanent)
	}
	return nil
}

// unusable marks the failure of a Computer that Computer no longer knows as
// one no retry changes.
func unusable(err error) error {
	if errors.Is(err, domain.ErrComputerNotUsable) {
		return fmt.Errorf("%w: %w", message.ErrPermanent, err)
	}
	return err
}
