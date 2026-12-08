package eventhandler

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/agent/application/query"
)

// LiveStreamPort reaches the open live streams of a Work, which
// StreamGateway serves its readers, with the Work's state as it is now. A
// frame is best effort; a reader that missed one is brought up to date when
// its stream reconnects.
type LiveStreamPort interface {
	PublishWorkState(context.Context, query.WorkView) error
}
