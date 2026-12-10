package query

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// The readers load a Root for a query that answers by the Root's own rules,
// such as who may read a definition's Soul or whether a Work may act now.
// They only read: a query never saves what it loaded, so the query side holds
// no write machinery. Infrastructure implements each beside the Root's
// Repository, over the same tables.

// AgentDefinitionReader loads an AgentDefinition by its id.
type AgentDefinitionReader interface {
	Get(ctx context.Context, agentID string) (*domain.AgentDefinition, error)
}

// AgentWorkReader loads an AgentWork by its id or by its definition's Work
// Key.
type AgentWorkReader interface {
	Get(ctx context.Context, workID string) (*domain.AgentWork, error)
	// FindByWorkKey returns the definition's Work of the Work Key, a closed
	// one included, or nil when there is none.
	FindByWorkKey(ctx context.Context, agentID string, key domain.WorkKey) (*domain.AgentWork, error)
}

// PersonalVariableSetReader loads a person's Personal Variable Set, the
// empty one for a person who keeps none yet.
type PersonalVariableSetReader interface {
	Get(ctx context.Context, personID string) (*domain.PersonalVariableSet, error)
}
