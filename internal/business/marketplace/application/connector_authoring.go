package application

import (
	"context"
	"errors"
	"time"

	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// ConnectorAuthoring is an owner's description of a Connector to add: its
// server, reached over "http" at URL or started over "stdio" with Command and
// Arguments, and how the catalog presents it.
type ConnectorAuthoring struct {
	Name         string
	Transport    string
	URL, Command string
	Arguments    []string
	Description  string
	Category     string
	Icon         *ConnectorIconImage
	// Provider is the declared Provider it signs in with; empty for none.
	Provider string
}

// ConnectorIconImage is an icon image as an owner uploads it.
type ConnectorIconImage struct {
	MediaType string
	Data      []byte
}

// ConnectorChange replaces an owned Connector's changeable facts: the
// address of a remote server or the command of a local one, its description
// and category.
type ConnectorChange struct {
	ConnectorID  string
	Version      int
	URL, Command string
	Arguments    []string
	Description  string
	Category     string
}

// ConnectorIconChange replaces an owned Connector's icon; a nil Icon removes it.
type ConnectorIconChange struct {
	ConnectorID string
	Version     int
	Icon        *ConnectorIconImage
}

// ConnectorCommand names an owned Connector at the version its owner read.
type ConnectorCommand struct {
	ConnectorID string
	Version     int
}

// icon takes an uploaded image as the Connector's icon; nil stays nil.
func (i *ConnectorIconImage) icon() (*domain.ConnectorIcon, error) {
	if i == nil {
		return nil, nil
	}
	icon, err := domain.NewConnectorIcon(i.MediaType, i.Data)
	if err != nil {
		return nil, err
	}
	return &icon, nil
}

// AddConnector adds a Private Connector for its owner; adding never installs.
func (a *Application) AddConnector(ctx context.Context, requester Requester, authoring ConnectorAuthoring) (ConnectorDetail, error) {
	owner, err := a.owners.ResolveOwner(ctx, requester)
	if err != nil {
		return ConnectorDetail{}, err
	}
	configuration, err := domain.NewMCPConfiguration(authoring.Transport, authoring.URL, authoring.Command, authoring.Arguments)
	if err != nil {
		return ConnectorDetail{}, err
	}
	icon, err := authoring.Icon.icon()
	if err != nil {
		return ConnectorDetail{}, err
	}
	addition := domain.ConnectorAddition{Name: authoring.Name, Configuration: configuration,
		Presentation: domain.CatalogPresentation{Description: authoring.Description, Category: authoring.Category, Icon: icon}}
	if authoring.Provider != "" {
		declaration, err := a.declaredProvider(authoring.Provider)
		if err != nil {
			return ConnectorDetail{}, err
		}
		addition.Provider = &declaration
	}
	connector, err := domain.AddConnector(owner, addition, a.platformNames)
	if err != nil {
		return ConnectorDetail{}, err
	}
	if err := a.connectors.Save(ctx, connector); err != nil {
		return ConnectorDetail{}, err
	}
	return a.connectorDetail(ctx, owner.ID, connector.ID)
}

// ChangeConnector replaces an owned Connector's connection, description and
// category; changes reach Works started afterwards.
func (a *Application) ChangeConnector(ctx context.Context, requester Requester, change ConnectorChange) (ConnectorDetail, error) {
	return a.changeConnector(ctx, requester, ConnectorCommand{ConnectorID: change.ConnectorID, Version: change.Version}, true, func(owner string, connector *domain.Connector, provider *domain.ProviderDeclaration) error {
		presentation := connector.Presentation
		presentation.Description, presentation.Category = change.Description, change.Category
		transport := "http"
		if change.URL == "" {
			transport = "stdio"
		}
		configuration, err := domain.NewMCPConfiguration(transport, change.URL, change.Command, change.Arguments)
		if err != nil {
			return err
		}
		return connector.Change(owner, configuration, presentation, provider)
	})
}

// ChangeConnectorIcon replaces or removes an owned Connector's icon.
func (a *Application) ChangeConnectorIcon(ctx context.Context, requester Requester, change ConnectorIconChange) (ConnectorDetail, error) {
	return a.changeConnector(ctx, requester, ConnectorCommand{ConnectorID: change.ConnectorID, Version: change.Version}, true, func(owner string, connector *domain.Connector, provider *domain.ProviderDeclaration) error {
		icon, err := change.Icon.icon()
		if err != nil {
			return err
		}
		presentation := connector.Presentation
		presentation.Icon = icon
		return connector.Change(owner, connector.Configuration, presentation, provider)
	})
}

// PublishConnector offers an owned Private Connector to every owner.
func (a *Application) PublishConnector(ctx context.Context, requester Requester, command ConnectorCommand) (ConnectorDetail, error) {
	return a.changeConnector(ctx, requester, command, false, func(owner string, connector *domain.Connector, _ *domain.ProviderDeclaration) error {
		return connector.Publish(owner, time.Now())
	})
}

// WithdrawConnector ends the offer of a Connector its publisher published.
func (a *Application) WithdrawConnector(ctx context.Context, requester Requester, command ConnectorCommand) (ConnectorDetail, error) {
	return a.changeConnector(ctx, requester, command, false, func(owner string, connector *domain.Connector, _ *domain.ProviderDeclaration) error {
		_, err := connector.Withdraw(domain.WithdrawingAuthority{Owner: owner})
		return err
	})
}

// WithdrawConnectorAsOperator ends the offer of any Published Connector an
// owner published, on the platform operator's command through the private
// API. Repeating it succeeds.
func (a *Application) WithdrawConnectorAsOperator(ctx context.Context, id string) (string, error) {
	connector, err := a.connectors.Get(ctx, id)
	if err != nil {
		return "", err
	}
	changed, err := connector.Withdraw(domain.WithdrawingAuthority{Operator: true})
	if err != nil || !changed {
		return connector.Name, err
	}
	return connector.Name, a.connectors.Save(ctx, connector)
}

// DeleteConnector ends an owned Private Connector's existence and dispatches
// its events in one transaction, so the deletion commits with their records;
// the Policy Remove deleted Connector's installation runs from that record
// after the commit (RemoveDeletedConnectorInstallation).
func (a *Application) DeleteConnector(ctx context.Context, requester Requester, command ConnectorCommand) error {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return err
	}
	connector, err := a.ownedConnector(ctx, owner, command)
	if err != nil {
		return err
	}
	if err := connector.Delete(owner, time.Now()); err != nil {
		return err
	}
	events := connector.Events()
	return a.transactions.Within(ctx, func(ctx context.Context) error {
		if err := a.connectors.Delete(ctx, connector); err != nil {
			return err
		}
		return a.events.DispatchAll(ctx, events)
	})
}

// RemoveDeletedConnectorInstallation realizes the Policy Remove deleted
// Connector's installation: the deleting owner's installation of the
// Connector is uninstalled and removed. It reconciles what is stored now, so
// an installation already gone is done, and running it again changes
// nothing; a failure is returned, for the Outbox to run it again.
func (a *Application) RemoveDeletedConnectorInstallation(ctx context.Context, deleted domain.PrivateConnectorDeleted) error {
	installation, err := a.installedConnectors.Get(ctx, deleted.OwnerID, deleted.ConnectorID)
	if errors.Is(err, domain.ErrConnectorInstallationNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	installation.Uninstall()
	return a.installedConnectors.Delete(ctx, installation)
}

// GetConnectorIcon reads the icon of a Connector the owner may see.
func (a *Application) GetConnectorIcon(ctx context.Context, requester Requester, id string) (*domain.ConnectorIcon, error) {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return nil, err
	}
	connector, err := a.connectors.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !connector.InCatalogOf(owner) && !connector.Owner.Is(owner) {
		if _, err := a.installedConnectors.Get(ctx, owner, id); err != nil {
			return nil, domain.ErrConnectorNotFound
		}
	}
	return connector.Presentation.Icon, nil
}

// changeConnector applies one owner command to the Connector at the version
// the owner read. A command that changes the connection or presentation gets
// its declared Provider's current declaration; publishing and withdrawing
// need none, so a Provider the deployment dropped never blocks them.
func (a *Application) changeConnector(ctx context.Context, requester Requester, command ConnectorCommand, withProvider bool, change func(string, *domain.Connector, *domain.ProviderDeclaration) error) (ConnectorDetail, error) {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return ConnectorDetail{}, err
	}
	connector, err := a.ownedConnector(ctx, owner, command)
	if err != nil {
		return ConnectorDetail{}, err
	}
	var provider *domain.ProviderDeclaration
	if binding := connector.ProviderAccessBinding; withProvider && binding != nil {
		declaration, err := a.declaredProvider(binding.Provider)
		if err != nil {
			return ConnectorDetail{}, err
		}
		provider = &declaration
	}
	if err := change(owner, connector, provider); err != nil {
		return ConnectorDetail{}, err
	}
	if err := a.connectors.Save(ctx, connector); err != nil {
		return ConnectorDetail{}, err
	}
	return a.connectorDetail(ctx, owner, connector.ID)
}

// ownedConnector loads a Connector the caller may see at the version read;
// whether the caller owns it is the Connector's own decision.
func (a *Application) ownedConnector(ctx context.Context, owner string, command ConnectorCommand) (*domain.Connector, error) {
	connector, err := a.visibleConnector(ctx, owner, command.ConnectorID)
	if err != nil {
		return nil, err
	}
	if connector.Version != command.Version {
		return nil, domain.ErrConcurrentModification
	}
	return connector, nil
}

func (a *Application) declaredProvider(name string) (domain.ProviderDeclaration, error) {
	if a.PersonalConnections == nil || a.providers == nil {
		return domain.ProviderDeclaration{}, ErrProviderUnavailable
	}
	declaration, ok := a.providers.Provider(domain.Provider(name))
	if !ok {
		return domain.ProviderDeclaration{}, ErrProviderUnavailable
	}
	return declaration, nil
}
