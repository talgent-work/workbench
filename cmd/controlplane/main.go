package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/go-jimu/components/config/loader"
	"github.com/go-jimu/components/logging"
	"github.com/talgent-work/workbench/internal/business/account"
	"github.com/talgent-work/workbench/internal/business/agent"
	"github.com/talgent-work/workbench/internal/business/computer"
	"github.com/talgent-work/workbench/internal/business/marketplace"
	"github.com/talgent-work/workbench/internal/business/storage"
	"github.com/talgent-work/workbench/internal/business/trace"
	internalpkg "github.com/talgent-work/workbench/internal/pkg"
	pkgclickhouse "github.com/talgent-work/workbench/internal/pkg/clickhouse"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
	"github.com/talgent-work/workbench/internal/pkg/idempotency"
	pkgkubernetes "github.com/talgent-work/workbench/internal/pkg/kubernetes"
	"github.com/talgent-work/workbench/internal/pkg/lifecyclelog"
	"github.com/talgent-work/workbench/internal/pkg/messagebus"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
	pkgredis "github.com/talgent-work/workbench/internal/pkg/redis"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
	"github.com/talgent-work/workbench/internal/pkg/telemetry"
	"go.uber.org/fx"
)

// Option supplies the Workbench core's configuration tree while retaining
// module resource names. An extension runs in its own process.
type Option struct {
	AgentStorage            agent.StorageConfig            `json:"agent-storage" yaml:"agent-storage" toml:"agent-storage"`
	AgentAccount            agent.AccountConfig            `json:"agent-account" yaml:"agent-account" toml:"agent-account"`
	Storage                 storage.Config                 `json:"storage" yaml:"storage" toml:"storage"`
	AgentRPC                agent.RPCConfig                `json:"agent-rpc" yaml:"agent-rpc" toml:"agent-rpc"`
	AgentPersonalVariables  agent.PersonalVariableConfig   `json:"agent-personal-variables" yaml:"agent-personal-variables" toml:"agent-personal-variables"`
	AgentMarketplace        agent.PluginCatalogConfig      `json:"agent-marketplace" yaml:"agent-marketplace" toml:"agent-marketplace"`
	AgentBuiltInPlugins     agent.BuiltInPluginsConfig     `json:"agent-built-in-plugins" yaml:"agent-built-in-plugins" toml:"agent-built-in-plugins"`
	AgentComputer           agent.ComputerConfig           `json:"agent-computer" yaml:"agent-computer" toml:"agent-computer"`
	Computer                computer.Config                `json:"computer" yaml:"computer" toml:"computer"`
	AgentExecution          agent.ExecutionConfig          `json:"agent-execution" yaml:"agent-execution" toml:"agent-execution"`
	AgentRecovery           agent.RecoveryConfig           `json:"agent-recovery" yaml:"agent-recovery" toml:"agent-recovery"`
	AgentCredentialChanges  agent.CredentialChangeConfig   `json:"agent-credential-changes" yaml:"agent-credential-changes" toml:"agent-credential-changes"`
	AgentInputChanges       agent.InputChangeConfig        `json:"agent-input-changes" yaml:"agent-input-changes" toml:"agent-input-changes"`
	AgentDeskAssignments    agent.DeskAssignmentConfig     `json:"agent-desk-assignments" yaml:"agent-desk-assignments" toml:"agent-desk-assignments"`
	AgentComputerPresence   agent.ComputerPresenceConfig   `json:"agent-computer-presence" yaml:"agent-computer-presence" toml:"agent-computer-presence"`
	AgentApplicationRemoval agent.ApplicationRemovalConfig `json:"agent-application-removal" yaml:"agent-application-removal" toml:"agent-application-removal"`
	fx.Out
	Logger         logging.Options   `json:"logger" toml:"logger" yaml:"logger"`
	HTTP           connectrpc.Option `json:"http" toml:"http" yaml:"http"`
	ExecutionMySQL database.Option   `name:"execution" json:"execution-mysql" toml:"execution-mysql" yaml:"execution-mysql"`
	Kafka          messagebus.Option `json:"kafka" toml:"kafka" yaml:"kafka"`
	// Outbox, Inbox and Idempotency are the policies of every context's
	// records in its own database; each zero field takes its default.
	Outbox      eventbus.OutboxOption  `json:"outbox" toml:"outbox" yaml:"outbox"`
	Inbox       messagebus.InboxOption `json:"inbox" toml:"inbox" yaml:"inbox"`
	Idempotency idempotency.Option     `json:"idempotency" toml:"idempotency" yaml:"idempotency"`
	NATS        pkgnats.Config         `json:"nats" toml:"nats" yaml:"nats"`
	Redis       pkgredis.Config        `json:"redis" toml:"redis" yaml:"redis"`

	// WorkbenchMySQL holds Storage's and Marketplace's records.
	WorkbenchMySQL       database.Option     `name:"workbench" json:"workbench-mysql" toml:"workbench-mysql" yaml:"workbench-mysql"`
	AccountMySQL         database.Option     `name:"account" json:"account-mysql" toml:"account-mysql" yaml:"account-mysql"`
	MarketplaceTaskQueue pkgtaskqueue.Option `name:"marketplace" json:"marketplace-taskqueue" toml:"marketplace-taskqueue" yaml:"marketplace-taskqueue"`
	// Agent recovery runs on its own workers: preparation may hold a worker for
	// minutes, so it has its own lane and concurrency.
	AgentTaskQueue            pkgtaskqueue.Option  `name:"agent" json:"agent-taskqueue" toml:"agent-taskqueue" yaml:"agent-taskqueue"`
	AgentPreparationTaskQueue pkgtaskqueue.Option  `name:"agent-preparation" json:"agent-preparation-taskqueue" toml:"agent-preparation-taskqueue" yaml:"agent-preparation-taskqueue"`
	Marketplace               marketplace.Config   `json:"marketplace" toml:"marketplace" yaml:"marketplace"`
	Account                   account.Config       `json:"account" toml:"account" yaml:"account"`
	Kubernetes                pkgkubernetes.Config `json:"kubernetes" toml:"kubernetes" yaml:"kubernetes"`
	// Storage renders Preview Copies on its own lane; its concurrency is the
	// conversions one replica runs at once.
	StoragePreviewTaskQueue     pkgtaskqueue.Option `name:"storage-preview" json:"storage-preview-taskqueue" toml:"storage-preview-taskqueue" yaml:"storage-preview-taskqueue"`
	StorageMaintenanceTaskQueue pkgtaskqueue.Option `name:"storage-maintenance" json:"storage-maintenance-taskqueue" toml:"storage-maintenance-taskqueue" yaml:"storage-maintenance-taskqueue"`
	// Account rotates signing keys hourly and forgets replaced refresh
	// secrets daily.
	AccountMaintenanceTaskQueue pkgtaskqueue.Option `name:"account-maintenance" json:"account-maintenance-taskqueue" toml:"account-maintenance-taskqueue" yaml:"account-maintenance-taskqueue"`
	// ClickHouse holds Work message streams, read for Work turn results.
	ClickHouse pkgclickhouse.Config `json:"clickhouse" toml:"clickhouse" yaml:"clickhouse"`

	// Trace reads native telemetry from its own database and asks the Project
	// access decision and Agent's Work access through their contracts.
	TraceClickHouse trace.ClickHouseConfig `json:"trace-clickhouse" toml:"trace-clickhouse" yaml:"trace-clickhouse"`
	TraceAccess     trace.AccessConfig     `json:"trace-access" toml:"trace-access" yaml:"trace-access"`
}

func main() {
	var opt Option
	if err := loader.Load(&opt, loader.WithConfigurationDirectory("./configs/controlplane", "defaults"), loader.WithConfigFilePrefix("controlplane")); err != nil {
		slog.Error("failed to load controlplane configuration", slog.Any("error", err))
		os.Exit(1)
	}
	if err := validateOption(opt); err != nil {
		slog.Error("invalid controlplane configuration", slog.Any("error", err))
		os.Exit(1)
	}
	app := fx.New(appOptions(opt)...)
	// The fx event log is silenced; report why the process could not start.
	if err := app.Err(); err != nil {
		slog.Error("controlplane could not be assembled", slog.Any("error", err))
		os.Exit(1)
	}
	startCtx, cancel := context.WithTimeout(context.Background(), app.StartTimeout())
	defer cancel()
	if err := app.Start(startCtx); err != nil {
		slog.Error("controlplane could not start", slog.Any("error", err))
		os.Exit(1)
	}
	// A runtime that cannot go on, such as a stopped Kafka consumer, shuts the
	// application down with a failure exit code so that the process restarts.
	shutdown := <-app.Wait()
	stopCtx, cancelStop := context.WithTimeout(context.Background(), app.StopTimeout())
	defer cancelStop()
	if err := app.Stop(stopCtx); err != nil {
		slog.Error("controlplane did not stop cleanly", slog.Any("error", err))
		os.Exit(1)
	}
	if shutdown.ExitCode != 0 {
		os.Exit(shutdown.ExitCode)
	}
}

func appOptions(opt Option) []fx.Option {
	return []fx.Option{
		lifecyclelog.Option,
		fx.StopTimeout(30 * time.Second),
		fx.Supply(opt),
		internalpkg.LoggerModule,
		telemetry.Module("controlplane"),
		database.Module(storage.Database),
		database.Module("execution"),
		database.Module(account.Database),
		internalpkg.RedisModule,
		connectrpc.Module,
		messagebus.PublisherModule,
		internalpkg.NATSLazyModule,
		internalpkg.LazyClickHouseModule,
		account.Module,
		storage.Module,
		marketplace.Module,
		computer.Module,
		agent.Module,
		agent.ExecutionModule,
		agent.CredentialChangeModule,
		agent.InputChangeModule,
		agent.DeskAssignmentModule,
		agent.ComputerPresenceModule,
		// Agent runs its own consumers of Marketplace's credential changes,
		// Storage's file changes, Computer's Desk seatings and Presence changes
		// and Account's Application removals.
		agent.ApplicationRemovalModule,
		agent.TurnResultModule,
		trace.Module,
		pkgtaskqueue.Module(marketplace.Queue),
		pkgtaskqueue.Module(storage.PreviewQueue),
		pkgtaskqueue.Module(storage.MaintenanceQueue),
		pkgtaskqueue.Module(account.MaintenanceQueue),
		pkgtaskqueue.Module(agent.RecoveryQueue),
		pkgtaskqueue.Module(agent.PreparationQueue),
		// Runs every context's dispatchers, Relays and purge loops, then the
		// listener, consumers and task lanes, and stops them in reverse.
		internalpkg.Lifecycle,
	}
}
