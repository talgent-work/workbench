package trace

import (
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/samber/oops"
	"github.com/talgent-work/contracts/gen/go/trace/public/v1/tracepublicv1connect"

	chdriver "github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/trace/application"
	"github.com/talgent-work/workbench/internal/business/trace/application/query"
	"github.com/talgent-work/workbench/internal/business/trace/infrastructure/access"
	"github.com/talgent-work/workbench/internal/business/trace/infrastructure/clickhouse"
	tracerpc "github.com/talgent-work/workbench/internal/business/trace/transport/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/authn"
	pkgclickhouse "github.com/talgent-work/workbench/internal/pkg/clickhouse"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
)

// ClickHouseConfig addresses the native telemetry database, apart from any
// other ClickHouse connection of the process hosting Trace.
type ClickHouseConfig struct {
	DSN string `json:"dsn" toml:"dsn" yaml:"dsn"`
}

// Validate requires the telemetry database; Trace has no fallback to another.
func (c ClickHouseConfig) Validate() error {
	if strings.TrimSpace(c.DSN) == "" {
		return oops.New("dsn is required")
	}
	return nil
}

// AccessConfig reaches the Work Caller access decision of each extension,
// Agent's Work access and Work attribution, and Account's Application
// Ownership Query.
type AccessConfig = access.Config

// Module runs inside controlplane; its telemetry connection stays
// private so it cannot be mistaken for the host's other ClickHouse use.
var Module = fx.Module(
	"business.trace",
	fx.Provide(fx.Private, func(lc fx.Lifecycle, cfg ClickHouseConfig) (chdriver.Conn, error) {
		return pkgclickhouse.NewConn(lc, pkgclickhouse.Config{DSN: cfg.DSN})
	}),
	fx.Provide(fx.Annotate(clickhouse.NewRepository,
		fx.As(new(query.NativeEvidenceQueryRepository)),
		fx.As(new(query.MeasurementQueryRepository)),
	)),
	fx.Provide(
		fx.Annotate(access.NewWorkCallerAccess, fx.As(new(query.WorkCallerAccessPort))),
		fx.Annotate(access.NewAgent, fx.As(new(query.AgentPort))),
		fx.Annotate(access.NewAccount, fx.As(new(query.AccountPort))),
	),
	fx.Provide(query.NewQueries),
	fx.Provide(application.NewApplication),

	fx.Invoke(func(app *application.Application, server connectrpc.Server) {
		server.Register(func(s *connect.Server) {
			tracepublicv1connect.RegisterTraceQueryServiceHandler(s, tracerpc.NewHandler(app))
		}, connectrpc.WithInterceptors(authn.NewPrincipalInterceptor()))
	}),
)
