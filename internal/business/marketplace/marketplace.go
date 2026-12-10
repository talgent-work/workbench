package marketplace

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/transaction"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/samber/oops"
	"github.com/talgent-work/contracts/gen/go/marketplace/private/v1/marketplaceprivatev1connect"
	"github.com/talgent-work/contracts/gen/go/marketplace/public/v1/marketplacepublicv1connect"
	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/query"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure"
	marketplaceaccount "github.com/talgent-work/workbench/internal/business/marketplace/infrastructure/account"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure/persistence"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure/publication"
	marketplaceconnect "github.com/talgent-work/workbench/internal/business/marketplace/transport/connectrpc"
	marketplacehttp "github.com/talgent-work/workbench/internal/business/marketplace/transport/http"
	"github.com/talgent-work/workbench/internal/pkg/authn"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
	"go.uber.org/fx"
)

// Directory is a private namespace on the existing mounted content volume.
// Owned archives persist there; release metadata is queried from MySQL.
type Config struct {
	Synchronization SynchronizationConfig `json:"synchronization" yaml:"synchronization" toml:"synchronization"`
	// Providers are the deployment's Provider declarations, keyed by name.
	Providers map[string]ProviderConfig `json:"providers" yaml:"providers" toml:"providers"`
	// Connectors are the platform Connectors people install, keyed by name.
	Connectors        map[string]PlatformConnectorEntry `json:"connectors" yaml:"connectors" toml:"connectors"`
	PlatformConnector PlatformConnectorConfig           `json:"platform-connector" yaml:"platform-connector" toml:"platform-connector"`
	Connections       ConnectionConfig                  `json:"connections" yaml:"connections" toml:"connections"`
	// Account locates Account's Application Ownership Query, which admits
	// an Application Owner to the Application's installations and Provider
	// Authorizations.
	Account   marketplaceaccount.Config `json:"account" yaml:"account" toml:"account"`
	Directory string                    `json:"directory" yaml:"directory" toml:"directory"`
	Name      string                    `json:"name" yaml:"name" toml:"name"`
	Owner     string                    `json:"owner" yaml:"owner" toml:"owner"`
}

func (c Config) Validate() error {
	if err := c.Synchronization.Validate(); err != nil {
		return err
	}
	if err := c.Account.Validate(); err != nil {
		return err
	}
	if !filepath.IsAbs(c.Directory) || strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Owner) == "" {
		return oops.New("marketplace: absolute catalog directory, name and owner are required")
	}
	return nil
}

type handlerParams struct {
	fx.In
	App     *application.Application
	Config  Config
	Handler *marketplaceconnect.Handler
	Catalog *marketplacehttp.CatalogHandler
	Server  connectrpc.Server
}

// Database is the Workbench core's MySQL engine, holding catalog and
// connection records; Queue is Marketplace's task lane.
const (
	Database = "workbench"
	Queue    = "marketplace"
)

// Context names Marketplace's records in the Workbench database: its Outbox
// records live in marketplace_outbox_records.
const Context = "marketplace"

var Module = fx.Module("business.marketplace",
	// The Outbox, Marketplace's only dispatcher, serves the connections too;
	// every message Marketplace publishes leaves through it.
	eventbus.Outbox(Context),
	fx.Invoke(publication.Bind),
	fx.Invoke(bindEventHandlers),
	ConnectionsModule,
	SynchronizationModule,
	pkgtaskqueue.Bind(Queue),
	database.Bind(Database),
	fx.Provide(func(config Config, db *jimuxorm.DB, logger *slog.Logger) (*infrastructure.CatalogStore, error) {
		if err := config.Validate(); err != nil {
			return nil, err
		}
		return infrastructure.NewCatalogStore(db, config.Directory, config.Name, config.Owner, logger)
	}),
	fx.Provide(fx.Annotate(infrastructure.NewInstalledPluginRepository,
		fx.As(new(domain.InstalledPluginRepository)), fx.As(new(query.InstalledPluginQueryRepository)),
	)),
	fx.Provide(infrastructure.NewConnectorRepository, infrastructure.NewInstalledConnectorRepository),
	fx.Provide(func(config Config, connectors *infrastructure.ConnectorRepository, installed *infrastructure.InstalledConnectorRepository, account *marketplaceaccount.Client,
		transactions transaction.Transactor, events event.Dispatcher, logger *slog.Logger) application.ConnectorDependencies {
		return application.ConnectorDependencies{Catalog: connectors, Installed: installed, CatalogQueries: connectors, InstalledQueries: installed,
			Publishers: account, PlatformNames: platformConnectorNames(config), Transactor: transactions, Events: events, Logger: logger}
	}),
	fx.Invoke(registerPlatformConnectors),
	fx.Provide(func(store *infrastructure.CatalogStore) application.PluginCatalogQueryRepository { return store }),
	fx.Provide(fx.Annotate(persistence.NewProviderAuthorizationQueries, fx.As(new(query.ProviderAuthorizationQueryRepository)))),
	fx.Provide(func(config Config, httpClient *http.Client) (*marketplaceaccount.Client, error) {
		return marketplaceaccount.NewClient(httpClient, config.Account)
	}),
	fx.Provide(func(ownership *marketplaceaccount.Client) *application.Owners {
		return application.NewOwners(ownership)
	}),
	fx.Provide(application.NewApplication, marketplaceconnect.NewHandler, marketplacehttp.NewCatalogHandler),
	fx.Invoke(func(params handlerParams) {
		params.Server.Register(func(public *connect.Server) {
			marketplacepublicv1connect.RegisterMarketplaceServiceHandler(public, params.Handler)
		}, connectrpc.WithInterceptors(authn.NewPrincipalInterceptor()))
		params.Server.Register(func(private *connect.Server) {
			marketplaceprivatev1connect.RegisterSelectionServiceHandler(private, marketplaceconnect.NewSelectionHandler(params.App, params.Config.Connections.CredentialToken))
			marketplaceprivatev1connect.RegisterConnectorOperationServiceHandler(private, marketplaceconnect.NewConnectorOperationHandler(params.App, params.Config.Connections.CredentialToken))
		})
		params.Server.Handle(marketplacehttp.ContentPath, params.Catalog)
	}),
)
