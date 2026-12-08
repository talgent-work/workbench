package commandtest

import (
	"context"
	"sync"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// InputSettlements records the settlements committed on their own; Err
// fails the commit.
type InputSettlements struct {
	mu       sync.Mutex
	Reported []domain.InputSettled
	Err      error
}

var _ command.SettledInputs = (*InputSettlements)(nil)

func (s *InputSettlements) Commit(_ context.Context, settled ...domain.InputSettled) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	s.Reported = append(s.Reported, settled...)
	return nil
}
