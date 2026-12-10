package plugincatalog_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/require"
	marketplaceprivatev1 "github.com/talgent-work/contracts/gen/go/marketplace/private/v1"
	"github.com/talgent-work/contracts/gen/go/marketplace/private/v1/marketplaceprivatev1connect"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/plugincatalog"
)

// Marketplace's not-found answer for a Plugin is the catalog not publishing
// it; any other refusal stays a failure of the call.
func TestAPluginMarketplaceDoesNotFindIsNotPublished(t *testing.T) {
	service := &withdrawnSelection{code: connect.CodeNotFound}
	mux := http.NewServeMux()
	srv := connect.NewServer()
	marketplaceprivatev1connect.RegisterSelectionServiceHandler(srv, service)
	connecthttp.Mount(mux, srv, connecthttp.WithReadMaxBytes(0))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client, err := plugincatalog.NewClient(server.Client(), plugincatalog.Config{Address: server.URL})
	require.NoError(t, err)
	_, err = client.ResolvePlugin(t.Context(), "owner", "retired")
	require.ErrorIs(t, err, domain.ErrPluginNotPublished)
	service.code = connect.CodeUnavailable
	_, err = client.ResolvePlugin(t.Context(), "owner", "retired")
	require.NotErrorIs(t, err, domain.ErrPluginNotPublished)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}

type withdrawnSelection struct {
	marketplaceprivatev1connect.UnimplementedSelectionServiceHandler
	code connect.Code
}

func (s *withdrawnSelection) ResolvePlugin(context.Context, *marketplaceprivatev1.ResolvePluginRequest) (*marketplaceprivatev1.ResolvePluginResponse, error) {
	return nil, connect.NewError(s.code, "marketplace: plugin release not found")
}
