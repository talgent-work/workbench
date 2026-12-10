package streamgateway_test

import (
	"log/slog"
	"net/http"
	"testing"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/streamgateway"
	pkgclickhouse "github.com/talgent-work/workbench/internal/pkg/clickhouse"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
	"github.com/talgent-work/workbench/internal/testsupport/connecttest"
)

// The module assembles from what cmd/streamgateway's runtime modules provide.
func TestModuleAssembles(t *testing.T) {
	err := fx.ValidateApp(
		fx.NopLogger,
		fx.Supply(slog.Default(), http.DefaultClient, streamgateway.AgentConfig{}, streamgateway.LiveConfig{}),
		fx.Provide(func() metric.MeterProvider { return noop.NewMeterProvider() }),
		fx.Provide(func() connectrpc.Server { return connecttest.NewServer() }),
		fx.Provide(func() *pkgclickhouse.LazyConn { return nil }, func() *pkgnats.LazyConn { return nil }),
		streamgateway.Module,
	)
	if err != nil {
		t.Fatal(err)
	}
}

// The Work access client needs Agent's absolute http(s) address and the
// control token.
func TestAgentConfigRequiresAnAddressAndAToken(t *testing.T) {
	for _, tc := range []struct {
		name    string
		config  streamgateway.AgentConfig
		wantErr bool
	}{
		{name: "complete", config: streamgateway.AgentConfig{Address: "http://agent:8080", ControlToken: "token"}},
		{name: "https", config: streamgateway.AgentConfig{Address: "https://agent.example", ControlToken: "token"}},
		{name: "zero", config: streamgateway.AgentConfig{}, wantErr: true},
		{name: "no token", config: streamgateway.AgentConfig{Address: "http://agent:8080"}, wantErr: true},
		{name: "blank token", config: streamgateway.AgentConfig{Address: "http://agent:8080", ControlToken: "  "}, wantErr: true},
		{name: "no scheme", config: streamgateway.AgentConfig{Address: "agent:8080", ControlToken: "token"}, wantErr: true},
		{name: "other scheme", config: streamgateway.AgentConfig{Address: "grpc://agent:8080", ControlToken: "token"}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.config.Validate(); (err != nil) != tc.wantErr {
				t.Fatalf("Validate() = %v, want error %v", err, tc.wantErr)
			}
		})
	}
}
