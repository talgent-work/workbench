package application

import (
	"context"
	"errors"

	"github.com/talgent-work/workbench/internal/business/marketplace/application/query"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// InstallationCommand names an installed Plugin at the version its owner
// read.
type InstallationCommand struct {
	Slug    string
	Version int
}

type InstallPlugin struct {
	Slug          string
	Configuration map[string]any
}

type SetConfiguration struct {
	InstallationCommand
	Values map[string]any
}

type DeleteConfiguration struct {
	InstallationCommand
	Names []string
}

func (a *Application) GetInstallation(ctx context.Context, requester Requester, slug string) (query.InstalledPlugin, error) {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	return a.installation(ctx, owner, slug)
}

func (a *Application) installation(ctx context.Context, owner, slug string) (query.InstalledPlugin, error) {
	plugin, err := a.installations.Get(ctx, owner, slug)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	return a.presentInstallation(ctx, AssembleInstalledPluginEntity(plugin))
}

func (a *Application) ListInstallations(ctx context.Context, requester Requester, afterSlug string, limit int) (query.InstalledPluginPage, error) {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return query.InstalledPluginPage{}, err
	}
	limit, err = pageLimit(limit)
	if err != nil {
		return query.InstalledPluginPage{}, err
	}
	page, err := a.queries.List(ctx, owner, afterSlug, limit)
	if err != nil {
		return query.InstalledPluginPage{}, err
	}
	for i := range page.Plugins {
		page.Plugins[i], err = a.presentInstallation(ctx, page.Plugins[i])
		if err != nil {
			return query.InstalledPluginPage{}, err
		}
	}
	return page, nil
}

func (a *Application) Install(ctx context.Context, requester Requester, command InstallPlugin) (query.InstalledPlugin, error) {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	existing, err := a.installations.Get(ctx, owner, command.Slug)
	if err == nil {
		return a.presentInstallation(ctx, AssembleInstalledPluginEntity(existing))
	}
	if !errors.Is(err, domain.ErrInstallationNotFound) {
		return query.InstalledPlugin{}, err
	}
	release, err := a.catalog.Get(ctx, command.Slug)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	plugin, err := domain.Install(owner, command.Slug, AssembleConfigurationDTO(command.Configuration), AssembleParameterDeclarationsDTO(release.Parameters))
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	if err = a.installations.Save(ctx, plugin); err != nil && !errors.Is(err, domain.ErrConcurrentModification) {
		return query.InstalledPlugin{}, err
	}
	// Reload after either insert or a concurrent install. The saved instance's
	// version is stale, and repeated install must not reset existing preferences.
	return a.installation(ctx, owner, command.Slug)
}

func (a *Application) Enable(ctx context.Context, requester Requester, command InstallationCommand) (query.InstalledPlugin, error) {
	plugin, err := a.loadForChange(ctx, requester, command)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	plugin.Enable()
	return a.save(ctx, plugin)
}

func (a *Application) Disable(ctx context.Context, requester Requester, command InstallationCommand) (query.InstalledPlugin, error) {
	plugin, err := a.loadForChange(ctx, requester, command)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	plugin.Disable()
	return a.save(ctx, plugin)
}

func (a *Application) SetConfiguration(ctx context.Context, requester Requester, command SetConfiguration) (query.InstalledPlugin, error) {
	plugin, err := a.loadForChange(ctx, requester, command.InstallationCommand)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	release, err := a.catalog.Get(ctx, command.Slug)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	if err = plugin.SetConfiguration(AssembleConfigurationDTO(command.Values), AssembleParameterDeclarationsDTO(release.Parameters)); err != nil {
		return query.InstalledPlugin{}, err
	}
	return a.save(ctx, plugin)
}

func (a *Application) DeleteConfiguration(ctx context.Context, requester Requester, command DeleteConfiguration) (query.InstalledPlugin, error) {
	plugin, err := a.loadForChange(ctx, requester, command.InstallationCommand)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	release, err := a.catalog.Get(ctx, command.Slug)
	if err != nil {
		return query.InstalledPlugin{}, err
	}
	if err = plugin.DeleteConfiguration(command.Names, AssembleParameterDeclarationsDTO(release.Parameters)); err != nil {
		return query.InstalledPlugin{}, err
	}
	return a.save(ctx, plugin)
}

func (a *Application) Uninstall(ctx context.Context, requester Requester, command InstallationCommand) error {
	plugin, err := a.loadForChange(ctx, requester, command)
	if errors.Is(err, domain.ErrInstallationNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	plugin.Uninstall()
	return a.installations.Delete(ctx, plugin)
}

func (a *Application) loadForChange(ctx context.Context, requester Requester, command InstallationCommand) (*domain.InstalledPlugin, error) {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return nil, err
	}
	plugin, err := a.installations.Get(ctx, owner, command.Slug)
	if err != nil {
		return nil, err
	}
	if command.Version != plugin.Version {
		return nil, domain.ErrConcurrentModification
	}
	return plugin, nil
}

func (a *Application) save(ctx context.Context, plugin *domain.InstalledPlugin) (query.InstalledPlugin, error) {
	if err := a.installations.Save(ctx, plugin); err != nil {
		return query.InstalledPlugin{}, err
	}
	return a.installation(ctx, plugin.OwnerID, plugin.Slug)
}
