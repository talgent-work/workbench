package execution

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"
	dispatcherprivatev1 "github.com/talgent-work/contracts/gen/go/dispatcher/private/v1"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

func (c *DispatcherControl) ListPendingInteractions(ctx context.Context, workID string) ([]command.PendingInteraction, error) {
	if strings.TrimSpace(workID) == "" {
		return nil, domain.ErrExecutionRequest
	}
	if strings.TrimSpace(c.token) == "" {
		return nil, domain.ErrExecutionRequest
	}
	request := &dispatcherprivatev1.ListPendingInteractionsRequest{WorkId: workID}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Authorization", "Bearer "+c.token)
	response, err := c.client.ListPendingInteractions(ctx, request)
	if connect.CodeOf(err) == connect.CodeUnavailable {
		return nil, unobservedError(ctx, workID, "pending interactions", err)
	}
	if err != nil {
		return nil, controlError(ctx, workID, "pending interactions", err)
	}
	result := make([]command.PendingInteraction, 0, len(response.Interactions))
	for _, item := range response.Interactions {
		interaction := command.PendingInteraction{ID: item.GetId(), ToolCallID: item.GetToolCallId(), ToolName: item.GetToolName(), Prompt: item.GetPrompt(), CanAlwaysAllow: item.GetCanAlwaysAllow(), QuestionInputJSON: item.GetQuestionInputJson(), ReplySubmitted: item.GetReplySubmitted(), TurnID: item.GetTurnId(), Agent: item.Agent}
		for _, rule := range item.GetSuggestedRules() {
			interaction.SuggestedRules = append(interaction.SuggestedRules, command.PermissionRule{ToolName: rule.GetToolName(), RuleContent: rule.GetRuleContent()})
		}
		result = append(result, interaction)
	}
	return result, nil
}
