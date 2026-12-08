package eventhandler

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// AccessWithdrawals is the use case that ends revoked stream access.
type AccessWithdrawals interface {
	EndRevokedReader(ctx context.Context, revoked domain.WorkShareRevoked) error
	EndUnretainedReaders(ctx context.Context, private domain.WorkMadePrivate) error
}

// WorkAccessWithdrawals realizes "End revoked stream access" for
// WorkShareRevoked and WorkMadePrivate. A repeat ends nothing more: the
// withdrawal carries the event's ID, and a reader already gone stays gone.
type WorkAccessWithdrawals struct{ withdrawals AccessWithdrawals }

func NewWorkAccessWithdrawals(withdrawals AccessWithdrawals) *WorkAccessWithdrawals {
	return &WorkAccessWithdrawals{withdrawals: withdrawals}
}

func (h *WorkAccessWithdrawals) ShareRevoked(ctx context.Context, revoked domain.WorkShareRevoked) error {
	return h.withdrawals.EndRevokedReader(ctx, revoked)
}

func (h *WorkAccessWithdrawals) MadePrivate(ctx context.Context, private domain.WorkMadePrivate) error {
	return h.withdrawals.EndUnretainedReaders(ctx, private)
}
