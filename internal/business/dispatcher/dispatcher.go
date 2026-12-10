package dispatcher

import (
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/samber/oops"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/agentfeedback"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/messagedelivery"
	dispatcherredis "github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/redis"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/unifiedmessagelog"
	"github.com/talgent-work/workbench/internal/pkg/nats"
)

type OwnershipConfig = dispatcherredis.OwnershipConfig

// AgentFeedbackConfig is where the dispatcher reports execution feedback to
// Agent and the token it presents there.
type AgentFeedbackConfig struct {
	Addr  string `json:"addr" toml:"addr" yaml:"addr"`
	Token string `json:"token" toml:"token" yaml:"token"`
}

// Validate requires both: every execution reports its feedback to Agent.
func (c AgentFeedbackConfig) Validate() error {
	if strings.TrimSpace(c.Addr) == "" || strings.TrimSpace(c.Token) == "" {
		return oops.New("dispatcher: Agent feedback address and token required")
	}
	return nil
}

// InstanceID names this replica in the replica set.
type InstanceID string

// Validate requires an ID: replicas sharing an empty one would share their
// liveness and owned Works. The process generates one when none is configured.
func (id InstanceID) Validate() error {
	if strings.TrimSpace(string(id)) == "" {
		return oops.New("dispatcher: instance ID required")
	}
	return nil
}

// GRPCAddr is the host:port peers dial to reach this replica.
type GRPCAddr string

// Validate requires a host and a port, since peers route Works here by it.
func (a GRPCAddr) Validate() error {
	host, port, err := net.SplitHostPort(string(a))
	if err != nil {
		return oops.With("grpc_addr", string(a)).Wrap(err)
	}
	if host == "" || port == "" {
		return oops.With("grpc_addr", string(a)).New("dispatcher: gRPC address needs a host and a port")
	}
	return nil
}

var Module = fx.Module("business.dispatcher",
	nativeExecutionModule,
	fx.Provide(func(instanceID InstanceID, grpcAddr GRPCAddr) dispatcherredis.Replica {
		return dispatcherredis.Replica{InstanceID: string(instanceID), Addr: string(grpcAddr)}
	}),
	fx.Provide(dispatcherredis.NewReplicaOwnership),
	fx.Provide(fx.Annotate(dispatcherredis.NewInputBuffer, fx.As(fx.Self()), fx.As(new(command.InputBuffer)))),
	fx.Provide(unifiedmessagelog.NewWriter),
	fx.Invoke(applyUnifiedMessageSchema),
	fx.Provide(newMessageDelivery),
	fx.Provide(func(client *http.Client, cfg AgentFeedbackConfig) command.ExecutionFeedbackReporter {
		return agentfeedback.NewClient(client, cfg.Addr, cfg.Token)
	}),
)

func applyUnifiedMessageSchema(lc fx.Lifecycle, log *unifiedmessagelog.Writer) {
	lc.Append(fx.Hook{OnStart: log.ApplySchema})
}

func newMessageDelivery(lc fx.Lifecycle, log *unifiedmessagelog.Writer, nc *nats.LazyConn, logger *slog.Logger) (*messagedelivery.Sink, error) {
	sink, err := messagedelivery.NewSink(log, messagedelivery.NewLiveNATSPublisher(nc), messagedelivery.NewDiagnosticNATSPublisher(nc), messagedelivery.NewDraftNATSPublisher(nc), logger)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{OnStop: sink.Close})
	return sink, nil
}
