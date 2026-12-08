package command

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// SettledInputs commits the settlements no change of a Work carries, such as
// one of an exiting process or of an input a closing Work dropped, together
// in a transaction of their own; each is then published to the caller that
// delivered the input, after commit, until the broker accepts it.
type SettledInputs interface {
	Commit(ctx context.Context, settled ...domain.InputSettled) error
}
