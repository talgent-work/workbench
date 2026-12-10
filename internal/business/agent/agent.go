// Package agent assembles capability admission and Session execution ownership.
package agent

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/go-jimu/components/message/inbox"
	"github.com/samber/oops"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
	"github.com/talgent-work/workbench/internal/pkg/messagebus"

	"github.com/talgent-work/contracts/gen/go/agent/private/v1/agentprivatev1connect"
	"github.com/talgent-work/contracts/gen/go/agent/public/v1/agentpublicv1connect"
	"github.com/talgent-work/contracts/gen/go/agent/public/v2/agentpublicv2connect"
	transport "github.com/talgent-work/workbench/internal/business/agent/transport/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/authn"

	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/access"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/application/standalonework"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure"
	agentaccount "github.com/talgent-work/workbench/internal/business/agent/infrastructure/account"
	agentcomputer "github.com/talgent-work/workbench/internal/business/agent/infrastructure/computer"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/execution"
	agentstorage "github.com/talgent-work/workbench/internal/business/agent/infrastructure/storage"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/workspacereading"
	"github.com/talgent-work/workbench/internal/pkg/database"
)

// StorageConfig locates Storage's contract.
type StorageConfig = agentstorage.Config

func newStorageClient(httpClient *http.Client, config StorageConfig) (*agentstorage.Client, error) {
	return agentstorage.NewClient(httpClient, config)
}

// ComputerConfig locates Computer's admission contract.
type ComputerConfig = agentcomputer.Config

func newComputerClient(httpClient *http.Client, config ComputerConfig, logger *slog.Logger) (*agentcomputer.Client, error) {
	return agentcomputer.NewClient(httpClient, config, logger)
}

// AccountConfig locates Account's private API: the User Directory and the
// Agent Account Command.
type AccountConfig = agentaccount.Config

// Context names Agent's records in its database: its Outbox and Inbox
// records live in agent_outbox_records and agent_inbox_records.
const Context = "agent"

// InboxTag names Agent's Inbox for the modules whose Message Handlers apply
// their messages in it.
const InboxTag = `name:"agent"`

type inboxIn struct {
	fx.In
	Inbox *inbox.Inbox `name:"agent"`
}

// RPCConfig separates control callers from execution-observation senders.
type RPCConfig struct {
	ControlToken  string `json:"control-token" toml:"control-token" yaml:"control-token"`
	FeedbackToken string `json:"feedback-token" toml:"feedback-token" yaml:"feedback-token"`
}

// Validate requires both tokens: the private API refuses every call
// without its control token, and every execution report without the
// feedback token.
func (c RPCConfig) Validate() error {
	if strings.TrimSpace(c.ControlToken) == "" || strings.TrimSpace(c.FeedbackToken) == "" {
		return oops.New("agent: the control token and the feedback token are required")
	}
	return nil
}

var Module = fx.Module("business.agent",
	pluginCatalogModule,
	database.Bind("execution"),
	// Agent's Outbox is the dispatcher of its use cases; pkg.Lifecycle runs
	// its Relay, which runs every handler of Agent's Domain Events after
	// commit until it succeeds.
	eventbus.Outbox(Context),
	eventHandlers,
	// Agent's Message Handlers apply each message once in its Inbox, which
	// DeskAssignmentModule takes under InboxTag.
	messagebus.Inbox(Context),
	fx.Provide(fx.Annotate(func(ib *inbox.Inbox) *inbox.Inbox { return ib }, fx.ResultTags(InboxTag))),
	fx.Provide(func(ib *inbox.Inbox) command.MessageInbox { return ib }),
	fx.Invoke(fx.Annotate(RegisterRPCHandlers, fx.ParamTags(``, ``, ``, `optional:"true"`))),
	fx.Invoke(RegisterStandaloneWorkHandlers),
	fx.Provide(fx.Annotate(agentaccount.NewClient, fx.As(new(command.AccountPort)))),
	fx.Provide(standalonework.New, fx.Private),
	fx.Provide(fx.Annotate(newLiveStreamPublisher, fx.As(new(eventhandler.LiveStreamPort)), fx.As(new(command.StreamAccessPort)))),
	fx.Provide(newWorkStateUpdates),
	// Every run of a Work takes a Desk on its Computer.
	fx.Provide(fx.Annotate(newComputerClient, fx.As(new(command.ComputerPort)))),
	// Each run of a Work is an AgentExecution; the Policies between the two
	// Roots pass the Work's execution requests and the execution's reports.
	fx.Provide(fx.Annotate(newCommittedExecutions, fx.As(fx.Self()), fx.As(new(domain.AgentExecutionRepository)))),
	// Each person's Personal Variables, and those each execution took at its
	// start, stay sealed under the Agent key.
	fx.Provide(newPersonalVariableSealer, fx.Private),
	fx.Provide(fx.Annotate(infrastructure.NewPersonalVariableSetRepository, fx.As(new(domain.PersonalVariableSetRepository)), fx.As(new(query.PersonalVariableSetReader)))),
	fx.Provide(command.NewExecutionCoordination),
	// Storage owns every space a Work uses; the workspace reader reads a
	// Cloud Work's Session Workspace through the same client.
	fx.Provide(fx.Annotate(newStorageClient, fx.As(new(command.StoragePort)), fx.As(new(workspacereading.StorageViews)))),
	// Application obtains what an execution's environment takes from the
	// authorities Agent does not own and hands it to the environment.
	fx.Provide(
		fx.Annotate(command.NewRepositoryAccess, fx.As(fx.Self()), fx.As(new(command.RepositorySupply))),
		fx.Annotate(command.NewServiceAccess, fx.As(fx.Self()), fx.As(new(command.ServiceSupply))),
		command.NewEnvironmentSupplies,
	),
	workspaceReading,
	fx.Provide(application.NewRequiredResponseReader),
	fx.Provide(fx.Annotate(command.NewInputAcceptance, fx.As(new(command.WorkInputs)))),
	fx.Provide(fx.Annotate(infrastructure.NewAgentDefinitionQueryRepository, fx.As(new(query.AgentDefinitionQueryRepository)))),
	fx.Provide(func() func() time.Time { return time.Now }, fx.Private),
	fx.Provide(BuiltInPluginsConfig.Plugins, fx.Private),
	fx.Provide(fx.Annotate(infrastructure.NewAgentDefinitionRepository, fx.As(new(domain.AgentDefinitionRepository)), fx.As(new(query.AgentDefinitionReader)))),
	fx.Provide(fx.Annotate(newCommittedWorks, fx.As(fx.Self()), fx.As(new(domain.AgentWorkRepository)), fx.As(new(query.AgentWorkReader)))),
	fx.Provide(newWorkAuthorizer),
	fx.Provide(fx.Annotate(command.NewCatalogPluginUpgrades, fx.As(new(command.PluginUpgrades)))),
	fx.Provide(newWorkQueryRepository),
	fx.Provide(fx.Annotate(execution.NewExecutionQueryRepository, fx.As(new(query.ExecutionQueryRepository)))),
	fx.Provide(
		query.NewGetWorkReportHandler,
		query.NewGetWorkViewHandler,
		query.NewListWorkLifecycleEventsHandler,
		query.NewListWorksHandler,
		command.NewSendWorkMessageHandler,
		command.NewReplyToWorkInteractionHandler,
		query.NewGetWorkOriginHandler,
		query.NewResolveWorkContextPositionHandler,
		query.NewResolveWorkStartsHandler,
		command.NewPrepareWorkExecutionHandler,
		command.NewRecoverWorkHandler,
		command.NewComputerReachHandler,
		query.NewListRecoveryWorksHandler,
		query.NewGetWorkPreparationHandler,
		query.NewListSubmittedPreparationsHandler,
		command.NewReconcileDesksHandler,
		command.NewResumeWorkHandler,
		command.NewRestartWorkHandler,
		command.NewEnsureAgentDefinitionHandler,
		command.NewChangeAgentAppearanceHandler,
		command.NewCreateWorkHandler,
		command.NewStopWorkHandler,
		command.NewEndWorkExecutionHandler,
		command.NewCloseWorkHandler,
		command.NewDeliverWorkInputHandler,
		command.NewDeliverInputChangeNoticeHandler,
		command.NewRespondWorkInteractionHandler,
		command.NewApplyExecutionFeedbackHandler,
		query.NewGetAgentDefinitionHandler,
		query.NewLocateWorkHandler,
		query.NewGetAgentDefinitionForPurposeHandler,
		query.NewResolveAgentsHandler,
		query.NewGetWorkHandler,
		query.NewAdmitAgentActionHandler,
		application.NewApplication,
	),
	fx.Provide(func() func(*domain.AgentDefinition) query.AgentDefinition { return application.AssembleAgentDefinition }, fx.Private),
	fx.Provide(func() func(*domain.AgentWork, *domain.AgentDefinition) query.AgentWork {
		return application.AssembleAgentWorkEntity
	}, fx.Private),
)

// newWorkAuthorizer decides Work access from the Owners the Work query
// repository reads.
func newWorkAuthorizer(works query.WorkQueryRepository) access.WorkAuthorizer {
	return access.NewWorkAuthorizer(works.WorkOwners)
}

// RegisterRPCHandlers serves the work and private APIs on the controlplane
// listener. recovery is nil where RecoveryModule is not composed.
func RegisterRPCHandlers(server connectrpc.Server, app *application.Application, config RPCConfig, recovery *application.Recovery) {
	// A public service admits the Principals its procedures declare.
	server.Register(func(public *connect.Server) {
		agentpublicv1connect.RegisterAgentWorkServiceHandler(public, transport.NewWorkHandler(app))
		agentpublicv1connect.RegisterIdentityServiceHandler(public, transport.NewIdentityHandler(app))
		agentpublicv1connect.RegisterWorkWorkspaceServiceHandler(public, transport.NewWorkWorkspaceHandler(app))
		agentpublicv1connect.RegisterPersonalVariableServiceHandler(public, transport.NewPersonalVariableHandler(app))
	}, connectrpc.WithInterceptors(authn.NewPrincipalInterceptor()))
	server.Register(func(private *connect.Server) {
		agentprivatev1connect.RegisterAgentServiceHandler(private, transport.NewAgentHandler(app, config.ControlToken))
		agentprivatev1connect.RegisterWorkAccessServiceHandler(private, transport.NewWorkAccessHandler(app, config.ControlToken))
		agentprivatev1connect.RegisterWorkAttributionServiceHandler(private, transport.NewWorkAttributionHandler(app, config.ControlToken))
		agentprivatev1connect.RegisterWorkspaceReadingServiceHandler(private, transport.NewWorkspaceReadingHandler(app, config.ControlToken))
		agentprivatev1connect.RegisterWorkFactsServiceHandler(private, transport.NewWorkFactsHandler(app, config.ControlToken))
		agentprivatev1connect.RegisterActingWorkServiceHandler(private, transport.NewActingWorkHandler(app, config.ControlToken))
		agentprivatev1connect.RegisterExecutionFeedbackServiceHandler(private, transport.NewFeedbackHandler(app, recovery, config.FeedbackToken))
	})
}

// RegisterStandaloneWorkHandlers serves an owner's Standalone Works and their
// files for the person the entry verified, and the Library reads for an Agent
// acting for the person its Work represents.
func RegisterStandaloneWorkHandlers(server connectrpc.Server, works *standalonework.StandaloneWorks) {
	server.Register(func(s *connect.Server) {
		agentpublicv2connect.RegisterWorkServiceHandler(s, transport.NewStandaloneWorkHandler(works))
		agentpublicv1connect.RegisterWorkFileServiceHandler(s, transport.NewWorkFileHandler(works))
	}, connectrpc.WithInterceptors(authn.NewPrincipalInterceptor()))
}
