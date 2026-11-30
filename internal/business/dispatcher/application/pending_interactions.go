package application

import "context"

type PendingInteraction struct {
	ID, ToolCallID, ToolName, Prompt string
	CanAlwaysAllow, ReplySubmitted   bool
	QuestionInputJSON, TurnID        string
	Agent                            *string
	// SuggestedRules are the rules Always allow remembers, as the Harness
	// suggests them; empty when it suggests none.
	SuggestedRules []PermissionRule
}

// PermissionRule is a native permission rule: a tool and, optionally, what the
// rule matches in its input.
type PermissionRule struct{ ToolName, RuleContent string }

type PendingInteractionsPort interface {
	ListPendingInteractions(ctx context.Context, workID string) ([]PendingInteraction, error)
}

func (a *Application) ListPendingInteractions(ctx context.Context, workID string) ([]PendingInteraction, error) {
	return a.interactions.ListPendingInteractions(ctx, workID)
}
