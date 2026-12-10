package eventhandler

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// WorkReclamations requests reclamation of a Cloud Work's Directories once
// the Work reaches Closed (Request Work reclamation). WorkClosed commits with
// the closure and this handler runs after it until the request is queued, so
// no closure loses its request. The request is a task keyed by the Work,
// which delivers it through Storage's contract until Storage accepts it, and
// Storage accepts a repeated request idempotently.
type WorkReclamations struct{ recovery WorkRecovery }

func NewWorkReclamations(recovery WorkRecovery) *WorkReclamations {
	return &WorkReclamations{recovery: recovery}
}

// Handle requests the reclamation of a Cloud Work; a Work on a Managed
// Computer mounted no Work Directories and requests none.
func (h *WorkReclamations) Handle(ctx context.Context, closed domain.WorkClosedEvent) error {
	if !closed.Cloud {
		return nil
	}
	return h.recovery.RequestWorkReclamation(ctx, closed.WorkID)
}
