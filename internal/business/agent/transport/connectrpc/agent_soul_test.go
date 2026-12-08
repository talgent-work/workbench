package connectrpc_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/require"
	agentpublicv1 "github.com/talgent-work/contracts/gen/go/agent/public/v1"
	"github.com/talgent-work/contracts/gen/go/agent/public/v1/agentpublicv1connect"
	agentmodule "github.com/talgent-work/workbench/internal/business/agent"
	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/testsupport/connecttest"
)

// Only an Owner reads or writes a Work Agent's Soul through the public API;
// the signed-in person comes from the trusted gateway, never the request.
func TestSoulIsReadAndWrittenOnlyByAnOwner(t *testing.T) {
	agents := &rpcAgents{items: map[string]*domain.AgentDefinition{}}
	definition, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"alice"}, Purpose: "work",
		UsageScope: domain.UsageScope{Kind: "employee", Reference: "alice"}})
	require.NoError(t, err)
	require.NoError(t, agents.Save(context.Background(), definition))
	app := &application.Application{Transactions: commandtest.NewTransactions(), Definitions: agents, Logger: slog.Default(),
		Commands: application.Commands{ChangeAgentSoul: command.NewChangeAgentSoulHandler(agents)},
		Queries:  application.Queries{GetAgentSoul: query.NewGetAgentSoulHandler(agents)},
	}
	server := connecttest.NewServer()
	agentmodule.RegisterRPCHandlers(server, app, agentmodule.RPCConfig{ControlToken: "control", FeedbackToken: "feedback"}, nil)
	address := connecttest.Start(t, server)
	public := agentpublicv1connect.NewAgentWorkServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, address, connecthttp.WithReadMaxBytes(0))))
	ctx := context.Background()

	_, err = public.GetAgentSoul(ctx, &agentpublicv1.GetAgentSoulRequest{AgentId: definition.ID})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = public.ChangeAgentSoul(ctx, &agentpublicv1.ChangeAgentSoulRequest{AgentId: definition.ID, Soul: "x"})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = public.GetAgentSoul(asUser(ctx, "mallory"), &agentpublicv1.GetAgentSoulRequest{AgentId: definition.ID})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = public.ChangeAgentSoul(asUser(ctx, "mallory"), &agentpublicv1.ChangeAgentSoulRequest{AgentId: definition.ID, Soul: "Leak."})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = public.ChangeAgentSoul(asUser(ctx, "alice"), &agentpublicv1.ChangeAgentSoulRequest{AgentId: definition.ID, Soul: strings.Repeat("a", domain.MaxSoulRunes+1)})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	changed, err := public.ChangeAgentSoul(asUser(ctx, "alice"), &agentpublicv1.ChangeAgentSoulRequest{AgentId: definition.ID, Soul: "  Be terse.  "})
	require.NoError(t, err)
	require.Equal(t, "Be terse.", changed.GetSoul())
	read, err := public.GetAgentSoul(asUser(ctx, "alice"), &agentpublicv1.GetAgentSoulRequest{AgentId: definition.ID})
	require.NoError(t, err)
	require.Equal(t, "Be terse.", read.GetSoul())
}
