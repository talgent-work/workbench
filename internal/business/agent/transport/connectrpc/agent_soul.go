package connectrpc

import (
	"context"
	"strings"

	"connectrpc.com/connect/v2"
	agentpublicv1 "github.com/talgent-work/contracts/gen/go/agent/public/v1"
	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/pkg/authn"
)

// currentConfigurer is who the request speaks for when it configures an
// Agent: the signed-in person or the Application; an Agent configures none.
func currentConfigurer(ctx context.Context) (application.AgentConfigurer, bool) {
	principal, _ := authn.PrincipalFrom(ctx)
	if found, ok := principal.Application(); ok && found.ID != "" {
		return application.AgentConfigurer{ApplicationID: found.ID}, true
	}
	if _, ok := principal.Agent(); ok {
		return application.AgentConfigurer{}, false
	}
	person, ok := authn.CurrentUserID(ctx)
	return application.AgentConfigurer{PersonID: person}, ok && person != ""
}

// definitionRequester resolves who asks the addressed definition.
func (h *WorkHandler) configurer(ctx context.Context, forbidden error) (application.AgentConfigurer, error) {
	configurer, ok := currentConfigurer(ctx)
	if !ok {
		return application.AgentConfigurer{}, connect.NewError(connect.CodeUnauthenticated, forbidden.Error()).WithCause(forbidden)
	}
	return configurer, nil
}

// GetAgentSoul reads an Agent's Soul for one of its Owners, a person or the
// Application, or for an Application's Agent's Application Owner.
func (h *WorkHandler) GetAgentSoul(ctx context.Context, request *agentpublicv1.GetAgentSoulRequest) (*agentpublicv1.GetAgentSoulResponse, error) {
	configurer, err := h.configurer(ctx, domain.ErrSoulForbidden)
	if err != nil {
		return nil, err
	}
	soul, err := h.application.GetAgentSoul(ctx, configurer, strings.TrimSpace(request.GetAgentId()))
	if err != nil {
		return nil, mapAgentError(err)
	}
	return &agentpublicv1.GetAgentSoulResponse{Soul: soul}, nil
}

// ChangeAgentSoul replaces an Agent's Soul for one of its Owners, a person or
// the Application, or for an Application's Agent's Application Owner.
func (h *WorkHandler) ChangeAgentSoul(ctx context.Context, request *agentpublicv1.ChangeAgentSoulRequest) (*agentpublicv1.ChangeAgentSoulResponse, error) {
	configurer, err := h.configurer(ctx, domain.ErrSoulForbidden)
	if err != nil {
		return nil, err
	}
	soul, err := h.application.ChangeAgentSoul(ctx, configurer, command.ChangeAgentSoul{AgentID: strings.TrimSpace(request.GetAgentId()), Soul: request.GetSoul()})
	if err != nil {
		return nil, mapAgentError(err)
	}
	return &agentpublicv1.ChangeAgentSoulResponse{Soul: soul}, nil
}
