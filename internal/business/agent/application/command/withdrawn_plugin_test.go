package command_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/testsupport/connectorcatalogtest"
)

// withdrawnCatalog publishes every Plugin but "retired", which its owner
// still has installed.
type withdrawnCatalog struct{}

func (withdrawnCatalog) ReadConnectorSelection(context.Context, string) (command.ConnectorSelection, error) {
	return command.ConnectorSelection{Catalog: []domain.CatalogConnector{connectorcatalogtest.Required()}}, nil
}

func (withdrawnCatalog) ListPersonalPlugins(context.Context, string) ([]domain.PersonalPlugin, error) {
	return []domain.PersonalPlugin{{Slug: "retired", Enabled: true}, {Slug: "review", Enabled: true}}, nil
}

func (withdrawnCatalog) ResolvePlugin(_ context.Context, _ string, slug string) (domain.PluginRelease, error) {
	if slug == "retired" {
		return domain.PluginRelease{}, domain.ErrPluginNotPublished
	}
	return personalCatalog{}.ResolvePlugin(context.Background(), "", slug)
}

func TestAStartGoesOnWithoutAnInstalledPluginTheCatalogWithdrew(t *testing.T) {
	catalog := commandtest.StartCatalog(withdrawnCatalog{}, ownerAuthorizationCatalog{})
	snapshot, err := command.ResolveStartupCapabilities(t.Context(), catalog, "owner", domain.StartupCapabilityInput{})
	require.NoError(t, err)
	require.Len(t, snapshot.Plugins, 1)
	require.Equal(t, "review", snapshot.Plugins[0].Release.Slug)

	_, err = command.ResolveStartupCapabilities(t.Context(), catalog, "owner", domain.StartupCapabilityInput{Plugins: []domain.PluginChoice{{Slug: "retired", Include: true}}})
	require.ErrorIs(t, err, domain.ErrPluginNotPublished, "a per-Work choice of a withdrawn Plugin fails the start")
	_, err = command.ResolveStartupCapabilities(t.Context(), catalog, "owner", domain.StartupCapabilityInput{RequiredPlugins: []string{"retired"}})
	require.ErrorIs(t, err, domain.ErrPluginNotPublished, "a required Plugin the catalog withdrew fails the start")
}
