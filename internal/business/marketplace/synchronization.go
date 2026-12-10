package marketplace

import (
	"log/slog"
	"time"

	"connectrpc.com/connect/v2"
	componenttask "github.com/go-jimu/components/task"
	"github.com/samber/oops"
	"github.com/talgent-work/contracts/gen/go/marketplace/private/v1/marketplaceprivatev1connect"
	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	catalogtask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure"
	transport "github.com/talgent-work/workbench/internal/business/marketplace/transport/connectrpc"
	"github.com/talgent-work/workbench/internal/business/marketplace/transport/taskhandler"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
	"go.uber.org/fx"
)

// Serving and acquisition share one CatalogStore inside the controlplane.
type SynchronizationConfig struct {
	Enabled         bool                                    `json:"enabled" yaml:"enabled" toml:"enabled"`
	IntervalSeconds int                                     `json:"interval-seconds" yaml:"interval-seconds" toml:"interval-seconds"`
	TimeoutSeconds  int                                     `json:"timeout-seconds" yaml:"timeout-seconds" toml:"timeout-seconds"`
	Acquisition     infrastructure.CatalogAcquisitionConfig `json:"acquisition" yaml:"acquisition" toml:"acquisition"`
}

func (c SynchronizationConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	if c.IntervalSeconds <= 0 || c.TimeoutSeconds <= 0 || c.TimeoutSeconds >= c.IntervalSeconds {
		return oops.New("marketplace: positive sync timeout shorter than interval required")
	}
	return c.Acquisition.Validate()
}

var SynchronizationModule = fx.Module("marketplace.synchronization",
	fx.Provide(func(config Config) SynchronizationConfig { return config.Synchronization }),
	fx.Provide(infrastructure.NewSynchronizationRuns),
	fx.Provide(func(config SynchronizationConfig, store *infrastructure.CatalogStore) (application.PluginSourcePort, error) {
		if !config.Enabled {
			return nil, nil
		}
		return infrastructure.NewCatalogSynchronizer(config.Acquisition, store)
	}),
	fx.Provide(func(config SynchronizationConfig, runs *infrastructure.SynchronizationRuns, synchronizer application.PluginSourcePort, enqueuer componenttask.Enqueuer, logger *slog.Logger) *application.CatalogSynchronization {
		return application.NewCatalogSynchronization(runs, synchronizer, enqueuer, time.Duration(config.TimeoutSeconds)*time.Second, config.Enabled, logger)
	}),
	fx.Invoke(func(schemas *componenttask.SchemaRegistry, lane componenttask.Registrar, app *application.CatalogSynchronization) error {
		return taskhandler.BindSynchronization(schemas, lane, app)
	}),
	fx.Provide(fx.Annotate(newSynchronizationPeriodicTasks, fx.ResultTags(pkgtaskqueue.PeriodicTasksTag(Queue)))),
	fx.Invoke(func(config Config, app *application.CatalogSynchronization, server connectrpc.Server) {
		// This private service authenticates the platform token itself; it does not
		// require a delegated human or expose its methods through the public gateway.
		server.Register(func(s *connect.Server) {
			marketplaceprivatev1connect.RegisterSynchronizationServiceHandler(s, transport.NewSynchronizationHandler(app, config.Connections.CredentialToken))
		})
	}),
)

func newSynchronizationPeriodicTasks(config SynchronizationConfig) ([]componenttask.Periodic, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if !config.Enabled {
		return nil, nil
	}
	schedule, err := componenttask.IntervalSchedule(time.Duration(config.IntervalSeconds) * time.Second)
	if err != nil {
		return nil, err
	}
	task, err := catalogtask.NewSynchronizeCatalog("")
	if err != nil {
		return nil, err
	}
	periodic, err := componenttask.NewPeriodic("marketplace.synchronize", schedule, task, componenttask.WithUnique(time.Duration(config.IntervalSeconds)*time.Second), componenttask.WithMaxRetry(2), componenttask.WithTimeout(30*time.Second))
	if err != nil {
		return nil, err
	}
	return []componenttask.Periodic{periodic}, nil
}
