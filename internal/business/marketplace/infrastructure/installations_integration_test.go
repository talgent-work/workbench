//go:build integration

package infrastructure_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/message"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/stretchr/testify/require"
	"github.com/talgent-work/contracts/gen/go/marketplace/private/v1/marketplaceprivatev1connect"
	marketplacepublicv1 "github.com/talgent-work/contracts/gen/go/marketplace/public/v1"
	"github.com/talgent-work/contracts/gen/go/marketplace/public/v1/marketplacepublicv1connect"
	"github.com/talgent-work/workbench/internal/business/marketplace"
	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure/persistence"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure/publication"
	transport "github.com/talgent-work/workbench/internal/business/marketplace/transport/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/authn"
	"github.com/talgent-work/workbench/internal/testsupport/connecttest"
	"github.com/talgent-work/workbench/internal/testsupport/mysqltest"
	"github.com/talgent-work/workbench/internal/testsupport/providertest"
	"github.com/talgent-work/workbench/internal/testsupport/relaytest"
	"google.golang.org/protobuf/types/known/structpb"
	"xorm.io/xorm"
)

// Only the synchronized catalog is controlled here. Requests pass through the
// generated client, production authentication, transport, application, domain,
// encryption and repository, using the production migration on isolated MySQL.
type catalogFixture struct{}

func (catalogFixture) Get(_ context.Context, slug string) (application.PluginRelease, error) {
	if slug != "reviewer" {
		return application.PluginRelease{}, application.ErrReleaseNotFound
	}
	return application.PluginRelease{Slug: slug, Source: "owned", Version: "1.0.0", RetrievalRef: "https://plugins.example.invalid/reviewer.zip", NativeEntry: []byte(`{"name":"reviewer","version":"1.0.0"}`), Parameters: map[string]application.ParameterDeclaration{
		"token":   {Type: "string", Title: "Token", Description: "Optional personal token", Sensitive: true},
		"enabled": {Type: "boolean", Title: "Feature", Description: "Feature switch", Default: true},
		"paths":   {Type: "string", Title: "Paths", Description: "Include paths", Multiple: true},
	}}, nil
}
func (catalogFixture) List(context.Context, string, int, string) (application.ReleasePage, error) {
	return application.ReleasePage{}, nil
}
func (catalogFixture) Marketplace(context.Context) ([]byte, error) {
	return []byte(`{"name":"fixture","owner":{"name":"test"},"plugins":[]}`), nil
}
func (catalogFixture) Name() string { return "fixture" }
func (catalogFixture) OpenArchive(context.Context, string) (io.ReadSeekCloser, error) {
	return nil, application.ErrArchiveNotFound
}

func setup(t *testing.T) (*xorm.Engine, *infrastructure.InstalledPluginRepository, *application.Application, marketplacepublicv1connect.MarketplaceServiceClient, *httptest.Server) {
	t.Helper()
	return setupWithCatalog(t, catalogFixture{})
}

func setupWithCatalog(t *testing.T, catalog application.PluginCatalogQueryRepository) (*xorm.Engine, *infrastructure.InstalledPluginRepository, *application.Application, marketplacepublicv1connect.MarketplaceServiceClient, *httptest.Server) {
	t.Helper()
	db, err := xorm.NewEngine("mysql", mysqltest.Database(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	jdb, err := jimuxorm.New(db)
	require.NoError(t, err)
	repository := infrastructure.NewInstalledPluginRepository(jdb)
	connectors, serve := connectorDependencies(t, jdb)
	app := application.NewApplication(repository, repository, catalog, persistence.NewProviderAuthorizationQueries(jdb), declaredConnections(jdb, nil), connectors)
	serve(app)
	path, handler := "/"+marketplacepublicv1connect.MarketplaceServiceName+"/", connecttest.Handler(func(s *connect.Server) {
		marketplacepublicv1connect.RegisterMarketplaceServiceHandler(s, transport.NewHandler(app))
	}, authn.NewPrincipalInterceptor())
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	selectionPath, selectionHandler := "/"+marketplaceprivatev1connect.SelectionServiceName+"/", connecttest.Handler(func(s *connect.Server) {
		marketplaceprivatev1connect.RegisterSelectionServiceHandler(s, transport.NewSelectionHandler(app, "selection-test"))
	})
	mux.Handle(selectionPath, selectionHandler)
	operationPath, operationHandler := "/"+marketplaceprivatev1connect.ConnectorOperationServiceName+"/", connecttest.Handler(func(s *connect.Server) {
		marketplaceprivatev1connect.RegisterConnectorOperationServiceHandler(s, transport.NewConnectorOperationHandler(app, "selection-test"))
	})
	mux.Handle(operationPath, operationHandler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return db, repository, app, marketplacepublicv1connect.NewMarketplaceServiceClient(connect.NewClient(connecthttp.NewTransport(server.Client(), server.URL))), server
}

// as is the context of a call the gateway made for user, carrying any further
// header pairs; an empty user signs no one in.
func as(ctx context.Context, user string, pairs ...string) context.Context {
	ctx, info := connect.NewClientContext(ctx)
	if user != "" {
		info.RequestHeader().Set(authn.HeaderAuthenticatedBy, "envoy")
		info.RequestHeader().Set(authn.HeaderPrincipal, "user")
		info.RequestHeader().Set(authn.HeaderSubject, user)
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		info.RequestHeader().Set(pairs[i], pairs[i+1])
	}
	return ctx
}

// delegated is a trusted service's call on user's behalf, as Agent reads a
// person's selection.
func delegated(ctx context.Context, user string, pairs ...string) context.Context {
	return as(ctx, "", append([]string{authn.HeaderServiceID, "agent", authn.HeaderDelegatedUserID, user}, pairs...)...)
}

func configuration(t *testing.T, values map[string]any) *structpb.Struct {
	t.Helper()
	result, err := structpb.NewStruct(values)
	require.NoError(t, err)
	return result
}

func TestPersonalPluginAPI(t *testing.T) {
	db, _, _, client, _ := setup(t)
	ctx := t.Context()
	_, err := client.InstallPlugin(as(ctx, ""), &marketplacepublicv1.InstallPluginRequest{Slug: "reviewer"})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	installed, err := client.InstallPlugin(as(ctx, "e6c7e756-007d-5236-a492-7f4b9be0b2e8"), &marketplacepublicv1.InstallPluginRequest{Slug: "reviewer", Configuration: configuration(t, map[string]any{"token": "private-token", "enabled": false, "paths": []any{"src", "docs"}})})
	require.NoError(t, err)
	require.Equal(t, uint32(1), installed.Plugin.Version)
	require.NotContains(t, installed.Plugin.Configuration.AsMap(), "token")
	require.Equal(t, []string{"token"}, installed.Plugin.RedactedParameters)
	require.Equal(t, false, installed.Plugin.Configuration.AsMap()["enabled"])
	require.Equal(t, []any{"src", "docs"}, installed.Plugin.Configuration.AsMap()["paths"])
	rows, err := db.QueryString("SELECT configuration FROM marketplace_installed_plugin WHERE owner_id = ? AND slug = ?", "e6c7e756-007d-5236-a492-7f4b9be0b2e8", "reviewer")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	// Sensitive is a display boundary: storage keeps typed JSON and
	// only queries redact it.
	require.JSONEq(t, `{"enabled":false,"paths":["src","docs"],"token":"private-token"}`, rows[0]["configuration"])
	_, err = client.GetInstalledPlugin(as(ctx, "cfe58e71-efc6-5336-8009-449ad568c42b"), &marketplacepublicv1.GetInstalledPluginRequest{Slug: "reviewer"})
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "another user cannot read the installation")
	_, err = client.SetPluginConfiguration(as(ctx, "e6c7e756-007d-5236-a492-7f4b9be0b2e8"), &marketplacepublicv1.SetPluginConfigurationRequest{Slug: "reviewer", Version: 1, Values: configuration(t, map[string]any{"enabled": "true"})})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	disabled, err := client.DisablePlugin(as(ctx, "e6c7e756-007d-5236-a492-7f4b9be0b2e8"), &marketplacepublicv1.DisablePluginRequest{Slug: "reviewer", Version: 1})
	require.NoError(t, err)
	require.False(t, disabled.Plugin.Enabled)
	repeated, err := client.InstallPlugin(as(ctx, "e6c7e756-007d-5236-a492-7f4b9be0b2e8"), &marketplacepublicv1.InstallPluginRequest{Slug: "reviewer"})
	require.NoError(t, err)
	require.False(t, repeated.Plugin.Enabled, "repeat install does not reset enablement")
	require.NotContains(t, repeated.Plugin.Configuration.AsMap(), "token")
	require.Equal(t, []string{"token"}, repeated.Plugin.RedactedParameters)
	_, err = client.EnablePlugin(as(ctx, "e6c7e756-007d-5236-a492-7f4b9be0b2e8"), &marketplacepublicv1.EnablePluginRequest{Slug: "reviewer", Version: 1})
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	deleted, err := client.DeletePluginConfiguration(as(ctx, "e6c7e756-007d-5236-a492-7f4b9be0b2e8"), &marketplacepublicv1.DeletePluginConfigurationRequest{Slug: "reviewer", Version: disabled.Plugin.Version, Names: []string{"token", "enabled"}})
	require.NoError(t, err)
	require.NotContains(t, deleted.Plugin.Configuration.AsMap(), "token")
	require.NotContains(t, deleted.Plugin.Configuration.AsMap(), "enabled", "deletion does not materialize the default")
	_, err = client.UninstallPlugin(as(ctx, "e6c7e756-007d-5236-a492-7f4b9be0b2e8"), &marketplacepublicv1.UninstallPluginRequest{Slug: "reviewer", Version: deleted.Plugin.Version})
	require.NoError(t, err)
	rows, err = db.QueryString("SELECT id FROM marketplace_installed_plugin WHERE owner_id = ? AND slug = ?", "e6c7e756-007d-5236-a492-7f4b9be0b2e8", "reviewer")
	require.NoError(t, err)
	require.Empty(t, rows, "uninstall removes the record, including ciphertext")
}

func TestPersonalInstallationConcurrencyAndPagination(t *testing.T) {
	_, repository, app, _, _ := setup(t)
	ctx := t.Context()
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			_, err := app.Install(ctx, person("owner"), application.InstallPlugin{Slug: "reviewer"})
			results <- err
		})
	}
	wg.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	original, err := repository.Get(ctx, "owner", "reviewer")
	require.NoError(t, err)
	stale, err := repository.Get(ctx, "owner", "reviewer")
	require.NoError(t, err)
	original.Disable()
	require.NoError(t, repository.Save(ctx, original))
	require.Equal(t, 1, original.Version, "Save must not pretend that the loaded instance is current")
	stale.Enable()
	require.ErrorIs(t, repository.Save(ctx, stale), domain.ErrConcurrentModification)
	for _, slug := range []string{"alpha", "omega"} {
		plugin, err := domain.Install("owner", slug, nil, nil)
		require.NoError(t, err)
		require.NoError(t, repository.Save(ctx, plugin))
	}
	first, err := app.ListInstallations(ctx, person("owner"), "", 2)
	require.NoError(t, err)
	require.Equal(t, "alpha", first.Plugins[0].Slug)
	require.Equal(t, "omega", first.Plugins[1].Slug)
	last, err := app.ListInstallations(ctx, person("owner"), first.NextCursor, 2)
	require.NoError(t, err)
	require.Len(t, last.Plugins, 1)
	require.Equal(t, "reviewer", last.Plugins[0].Slug)
	require.Empty(t, last.NextCursor)
	other, err := app.ListInstallations(ctx, person("other"), "", 2)
	require.NoError(t, err)
	require.Empty(t, other.Plugins)
}

// declaredConnections declares github and an enterprise identity provider
// whose target credentials never expire, as a deployment does.
// connectorDependencies reach the real Connector tables and Marketplace's
// Outbox on them, whose Relay runs Marketplace's publications and its
// reactions to its own events; the deployment's Platform Connectors are
// talgent and github. The Application built on them is handed to served,
// as the module binds it before the Relay starts.
func connectorDependencies(t *testing.T, db *jimuxorm.DB) (application.ConnectorDependencies, func(*application.Application)) {
	t.Helper()
	connectors, installed := infrastructure.NewConnectorRepository(db), infrastructure.NewInstalledConnectorRepository(db)
	served := &servedApplication{}
	ob, _ := relaytest.Start(t, db, marketplace.Context, func(ob *outbox.Outbox, pub message.Publisher) error {
		return errors.Join(publication.Bind(ob, pub), outbox.Bind(ob, eventhandler.RemoveDeletedConnectorInstallationName,
			eventhandler.NewRemoveDeletedConnectorInstallation(served).Handle))
	})
	return application.ConnectorDependencies{Catalog: connectors, Installed: installed, CatalogQueries: connectors, InstalledQueries: installed,
		Publishers: publisherNames{}, PlatformNames: []string{"github", "talgent"}, Transactor: db.Manager(), Events: ob}, served.set
}

// servedApplication is the Application the Relay's handlers reach, built
// after the Relay started.
type servedApplication struct {
	app atomic.Pointer[application.Application]
}

func (s *servedApplication) set(app *application.Application) { s.app.Store(app) }

func (s *servedApplication) RemoveDeletedConnectorInstallation(ctx context.Context, deleted domain.PrivateConnectorDeleted) error {
	return s.app.Load().RemoveDeletedConnectorInstallation(ctx, deleted)
}

// publisherNames is Account's answer for the people and Applications the
// tests name.
type publisherNames struct{}

func (publisherNames) PersonNames(_ context.Context, ids []string) (map[string]string, error) {
	names := map[string]string{}
	for _, id := range ids {
		names[id] = "Person " + id[len(id)-2:]
	}
	return names, nil
}

func (publisherNames) ApplicationName(_ context.Context, id string) (string, error) {
	return "Application " + id[len(id)-2:], nil
}

func declaredConnections(db *jimuxorm.DB, owners *application.Owners) *application.PersonalConnections {
	return application.NewPersonalConnections(application.ConnectionDependencies{Authorizations: persistence.NewProviderAuthorizations(db),
		Queries: persistence.NewProviderAuthorizationQueries(db), Providers: providertest.Declarations{providertest.GitHub(), providertest.Enterprise()}, Owners: owners})
}

// person is a request a person makes for their own.
func person(id string) application.Requester {
	return application.Requester{Caller: application.Caller{UserID: id}}
}
