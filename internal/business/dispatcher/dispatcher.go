package dispatcher

import (
	"log/slog"
	"net/http"

	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/agentfeedback"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/messagedelivery"
	dispatcherredis "github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/redis"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/unifiedmessagelog"
	"github.com/talgent-work/workbench/internal/pkg/nats"
)

type OwnershipConfig = dispatcherredis.OwnershipConfig

type AgentFeedbackConfig struct {
	Addr  string `json:"addr" toml:"addr" yaml:"addr"`
	Token string `json:"token" toml:"token" yaml:"token"`
}

type InstanceID string

type GRPCAddr string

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
