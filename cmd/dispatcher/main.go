package main

import (
	"log/slog"
	"os"

	"github.com/go-jimu/components/config/loader"
	"github.com/go-jimu/components/logging"
	"github.com/google/uuid"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/dispatcher"
	internalpkg "github.com/talgent-work/workbench/internal/pkg"
	pkgclickhouse "github.com/talgent-work/workbench/internal/pkg/clickhouse"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/lifecyclelog"
	"github.com/talgent-work/workbench/internal/pkg/messagebus"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
	pkgredis "github.com/talgent-work/workbench/internal/pkg/redis"
)

// Option is the top-level configuration tree for the dispatcher service.
type Option struct {
	fx.Out
	AgentFeedback   dispatcher.AgentFeedbackConfig   `json:"agent-feedback" toml:"agent-feedback" yaml:"agent-feedback"`
	NativeExecution dispatcher.NativeExecutionConfig `json:"native-execution" toml:"native-execution" yaml:"native-execution"`

	Logger     logging.Options            `json:"logger" toml:"logger" yaml:"logger"`
	HTTP       connectrpc.Option          `json:"http" toml:"http" yaml:"http"`
	Redis      pkgredis.Config            `json:"redis" toml:"redis" yaml:"redis"`
	ClickHouse pkgclickhouse.Config       `json:"clickhouse" toml:"clickhouse" yaml:"clickhouse"`
	Kafka      messagebus.Option          `json:"kafka" toml:"kafka" yaml:"kafka"`
	NATS       pkgnats.Config             `json:"nats" toml:"nats" yaml:"nats"`
	Ownership  dispatcher.OwnershipConfig `json:"ownership" toml:"ownership" yaml:"ownership"`
	InstanceID dispatcher.InstanceID      `json:"instance_id" toml:"instance_id" yaml:"instance_id"`
	GRPCAddr   dispatcher.GRPCAddr        `json:"grpc_addr" toml:"grpc_addr" yaml:"grpc_addr"`
}

func main() {
	var opt Option
	if err := loader.Load(&opt, loader.WithConfigurationDirectory("./configs/dispatcher", "defaults"), loader.WithConfigFilePrefix("dispatcher")); err != nil {
		slog.Error("failed to load configuration", logging.Error(err))
		os.Exit(1)
	}
	if opt.InstanceID == "" {
		opt.InstanceID = dispatcher.InstanceID("disp-" + uuid.Must(uuid.NewV7()).String()[:8])
	}
	if err := validateOption(opt); err != nil {
		slog.Error("invalid configuration", logging.Error(err))
		os.Exit(1)
	}

	app := fx.New(
		lifecyclelog.Option,
		fx.Supply(opt),
		internalpkg.Module,
		connectrpc.Module,
		pkgredis.Module,
		messagebus.Module,
		pkgclickhouse.Module,
		pkgnats.Module,
		dispatcher.Module,
		internalpkg.Lifecycle,
	)
	app.Run()
}
