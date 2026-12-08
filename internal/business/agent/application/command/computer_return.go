package command

import (
	"context"
	"errors"
)

// ComputerReturnHandler applies a Managed Computer's return of reach: the
// Works on it take its current Presence, ending their Disconnection, and the
// machine is reconciled and the Resumes its unreachability refused are
// retried. Each step applies what Computer says now and is idempotent, so a
// retry repeats both.
type ComputerReturnHandler struct {
	reach        *ComputerReachHandler
	reconnection *ComputerReconnectionHandler
}

func NewComputerReturnHandler(reach *ComputerReachHandler, reconnection *ComputerReconnectionHandler) *ComputerReturnHandler {
	return &ComputerReturnHandler{reach: reach, reconnection: reconnection}
}

// Returned applies both steps, each regardless of the other's outcome, and
// returns their failures together.
func (h *ComputerReturnHandler) Returned(ctx context.Context, computerID string) error {
	return errors.Join(h.reach.PresenceChanged(ctx, computerID), h.reconnection.Reconnected(ctx, computerID))
}
