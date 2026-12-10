// Package computergateway is the Computer Gateway: the public endpoint every
// Managed Computer's Talgent Computer connects out to. It holds
// each machine's one connection, records in Redis which replica holds it,
// and reports reach to Computer. It holds no data of its own and is not a
// Bounded Context.
package computergateway

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/samber/oops"
	"go.uber.org/fx"

	"github.com/talgent-work/contracts/gen/go/computer/private/v1/computerprivatev1connect"
	"github.com/talgent-work/workbench/internal/business/computergateway/infrastructure/connectionrecord"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
)

// Config is the Gateway's deployment configuration.
type Config struct {
	// ComputerAddress and ControlToken reach Computer's private contract.
	ComputerAddress string `json:"computer-address" yaml:"computer-address" toml:"computer-address"`
	ControlToken    string `json:"control-token" yaml:"control-token" toml:"control-token"`
	// Replica names this replica; Endpoint is where it takes forwarded calls.
	Replica  string `json:"replica" yaml:"replica" toml:"replica"`
	Endpoint string `json:"endpoint" yaml:"endpoint" toml:"endpoint"`
	// ReleaseVersion is the Talgent Computer release, X.Y.Z, that the platform
	// release this deployment runs has on npm; empty for a deployment that is
	// no release.
	ReleaseVersion string `json:"release-version" yaml:"release-version" toml:"release-version"`
}

// Validate refuses a configuration missing what the Gateway needs to start.
func (c Config) Validate() error {
	for name, value := range map[string]string{"computer address": c.ComputerAddress, "control token": c.ControlToken, "replica": c.Replica, "endpoint": c.Endpoint} {
		if strings.TrimSpace(value) == "" {
			return oops.Errorf("computer gateway: %s is required", name)
		}
	}
	if c.ReleaseVersion != "" && !releaseVersion.MatchString(c.ReleaseVersion) {
		return oops.New("computer gateway: release version must be X.Y.Z or empty")
	}
	return nil
}

var Module = fx.Module("business.computergateway",
	fx.Provide(fx.Private, connectionrecord.NewWriter, connectionrecord.NewReader),
	fx.Provide(newGateway),
	fx.Invoke(register),
)

func newGateway(lc fx.Lifecycle, config Config, client *http.Client, records *connectionrecord.Writer, reader *connectionrecord.Reader, logger *slog.Logger) (*Gateway, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	token := "Bearer " + config.ControlToken
	computers := computerprivatev1connect.NewConnectionServiceClient(connect.NewClient(connecthttp.NewTransport(client, strings.TrimRight(config.ComputerAddress, "/"),
		connecthttp.WithReadMaxBytes(0),
	), func(next connect.ClientFunc) connect.ClientFunc {
		return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
			if info, ok := connect.CallInfoForClientContext(ctx); ok {
				info.RequestHeader().Set("Authorization", token)
			}
			return next(ctx, spec)
		}
	}))
	gateway := NewGateway(computers, records, reader, Replica{Name: config.Replica, Endpoint: config.Endpoint, ControlToken: config.ControlToken, TargetVersion: config.ReleaseVersion}, logger)
	lc.Append(fx.StopHook(gateway.Stop))
	return gateway, nil
}

func register(server connectrpc.Server, gateway *Gateway, config Config) {
	server.Handle("GET /computer/v1/connect", http.HandlerFunc(gateway.ServeConnect))
	server.Handle("GET /computer/v1/release", Release{Version: config.ReleaseVersion})
	// The relay is reached inside the cluster only; no public route leads here.
	server.Handle("/relay/{computer}/works/{work}", http.HandlerFunc(gateway.ServeRelay))
	server.Handle("/relay/{computer}/works/{work}/{rest...}", http.HandlerFunc(gateway.ServeRelay))
	server.Handle("/relay/{computer}/reconciliation", http.HandlerFunc(gateway.ServeMachineRelay))
}
