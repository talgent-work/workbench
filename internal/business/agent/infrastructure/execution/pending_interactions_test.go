package execution_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"

	dispatcherprivatev1 "github.com/talgent-work/contracts/gen/go/dispatcher/private/v1"
	"github.com/talgent-work/contracts/gen/go/dispatcher/private/v1/dispatcherprivatev1connect"
	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/execution"
	"github.com/talgent-work/workbench/internal/testsupport/connecttest"
)

type pendingServer struct {
	dispatcherprivatev1connect.UnimplementedExecutionServiceHandler
}

func (pendingServer) ListPendingInteractions(context.Context, *dispatcherprivatev1.ListPendingInteractionsRequest) (*dispatcherprivatev1.ListPendingInteractionsResponse, error) {
	return &dispatcherprivatev1.ListPendingInteractionsResponse{Interactions: []*dispatcherpublicv1.PendingInteraction{{
		Id: "permission", ToolName: "Bash", CanAlwaysAllow: true,
		SuggestedRules: []*dispatcherpublicv1.PermissionRule{{ToolName: "Bash", RuleContent: "npm test"}, {ToolName: "Read"}},
	}}}, nil
}

// The rules Always allow remembers reach the Work's reader as the Harness
// suggested them.
func TestPendingInteractionsCarryTheSuggestedRules(t *testing.T) {
	handler := connecttest.Handler(func(s *connect.Server) {
		dispatcherprivatev1connect.RegisterExecutionServiceHandler(s, pendingServer{})
	})
	remote := httptest.NewServer(handler)
	t.Cleanup(remote.Close)
	control := execution.NewDispatcherControl(remote.Client(), remote.URL, "control-test")
	pending, err := control.ListPendingInteractions(context.Background(), "work")
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, []command.PermissionRule{{ToolName: "Bash", RuleContent: "npm test"}, {ToolName: "Read"}}, pending[0].SuggestedRules)
}
