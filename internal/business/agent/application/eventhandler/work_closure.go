package eventhandler

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// WorkRecovery is the use cases of the Work's recovery the closure handlers
// delegate to. Each queues a task keyed by the Work, so a repeated event
// collapses into the task already queued.
type WorkRecovery interface {
	// WakeWork queues the Work's recovery, which owns the consequences of
	// closing it durably.
	WakeWork(ctx context.Context, workID string) error
	// RequestWorkReclamation queues the Work Reclamation Request of a Cloud
	// Work that reached Closed.
	RequestWorkReclamation(ctx context.Context, closed domain.WorkClosedEvent) error
}

// WorkClosures carries out the consequences of closing a Work by waking the
// Work's recovery: a running Work is stopped first and closed once its
// execution ends, and entering Closing empties its input buffer.
type WorkClosures struct{ recovery WorkRecovery }

func NewWorkClosures(recovery WorkRecovery) *WorkClosures { return &WorkClosures{recovery: recovery} }

// ExecutionEnded applies a close request the Work kept while it was running.
func (h *WorkClosures) ExecutionEnded(ctx context.Context, ended domain.WorkExecutionEnded) error {
	return disposition(h.recovery.WakeWork(ctx, ended.WorkID))
}

// ClosingEntered empties the input buffer of a Work that entered Closing.
func (h *WorkClosures) ClosingEntered(ctx context.Context, closing domain.WorkClosingEntered) error {
	return disposition(h.recovery.WakeWork(ctx, closing.WorkID))
}
