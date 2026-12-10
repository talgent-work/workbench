package eventhandler

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// RemovedApplicationWorks is the use case the close of a removed
// Application's Works delegates to. It queues one task per unclosed Work,
// keyed by the Work, so a repeated event collapses into the tasks already
// queued.
type RemovedApplicationWorks interface {
	CloseApplicationWorks(ctx context.Context, removed domain.ApplicationRemovalRecorded) error
}

// RemovedApplicationCloses queues the closes of a removed Application's Works
// (Close removed Application's Works) once the removal committed, so a
// removal that rolls back leaves no close queued.
type RemovedApplicationCloses struct{ works RemovedApplicationWorks }

func NewRemovedApplicationCloses(works RemovedApplicationWorks) *RemovedApplicationCloses {
	return &RemovedApplicationCloses{works: works}
}

func (h *RemovedApplicationCloses) Handle(ctx context.Context, removed domain.ApplicationRemovalRecorded) error {
	return h.works.CloseApplicationWorks(ctx, removed)
}
