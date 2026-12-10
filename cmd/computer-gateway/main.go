// Command computer-gateway runs the Computer Gateway, which every Managed
// Computer's Talgent Computer connects out to.
package main

import (
	"log/slog"
	"os"

	"github.com/go-jimu/components/config/loader"
	"github.com/go-jimu/components/logging"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/computergateway"
	internalpkg "github.com/talgent-work/workbench/internal/pkg"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/lifecyclelog"
	pkgredis "github.com/talgent-work/workbench/internal/pkg/redis"
)

// Option is the configuration tree, from configs/computer-gateway/defaults.yml.
type Option struct {
	fx.Out

	Logger  logging.Options        `json:"logger" toml:"logger" yaml:"logger"`
	HTTP    connectrpc.Option      `json:"http" toml:"http" yaml:"http"`
	Redis   pkgredis.Config        `json:"redis" toml:"redis" yaml:"redis"`
	Gateway computergateway.Config `json:"gateway" toml:"gateway" yaml:"gateway"`
}

func main() {
	var opt Option
	if err := loader.Load(&opt, loader.WithConfigurationDirectory("./configs/computer-gateway", "defaults"), loader.WithConfigFilePrefix("computer-gateway")); err != nil {
		slog.Error("failed to load configuration", logging.Error(err))
		os.Exit(1)
	}
	if err := validateOption(opt); err != nil {
		slog.Error("invalid configuration", logging.Error(err))
		os.Exit(1)
	}
	fx.New(
		lifecyclelog.Option,
		fx.Supply(opt),
		internalpkg.LoggerModule,
		connectrpc.Module,
		internalpkg.RedisModule,
		computergateway.Module,
		internalpkg.Lifecycle,
	).Run()
}
