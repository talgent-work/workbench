package agent

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	sdk "github.com/alibaba/OpenSandbox/sdks/sandbox/go"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/samber/oops"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/execution"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/opensandbox"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/platformcatalog"
	"github.com/talgent-work/workbench/internal/business/agent/transport/telemetryingest"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/database"
	"go.uber.org/fx"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/client-go/kubernetes"
)

type ExecutionClientConfig struct {
	Address string `json:"address" yaml:"address" toml:"address"`
	Token   string `json:"token" yaml:"token" toml:"token"`
}

type ExecutionConfig struct {
	NetworkAllow []string `json:"network-allow" yaml:"network-allow" toml:"network-allow"`
	// Models names the mounted Model Template and Model Configuration files.
	Models      platformcatalog.Config `json:"models" yaml:"models" toml:"models"`
	NetworkDeny []string               `json:"network-deny" yaml:"network-deny" toml:"network-deny"`
	// EnterpriseNetworks and ClusterNetworks hold ENTERPRISE_NETWORKS and
	// CLUSTER_NETWORKS of the deployment's environment, which also renders
	// the sandbox NetworkPolicy from them (execution.ParseSandboxNetworks).
	EnterpriseNetworks  string                       `json:"enterprise-networks" yaml:"enterprise-networks" toml:"enterprise-networks"`
	ClusterNetworks     string                       `json:"cluster-networks" yaml:"cluster-networks" toml:"cluster-networks"`
	CredentialTransport string                       `json:"credential-transport" yaml:"credential-transport" toml:"credential-transport"`
	OpenSandbox         opensandbox.Config           `json:"opensandbox" yaml:"opensandbox" toml:"opensandbox"`
	Native              execution.NativeLaunchConfig `json:"native" yaml:"native" toml:"native"`
	Image               string                       `json:"image" yaml:"image" toml:"image"`
	Requests            map[string]string            `json:"requests" yaml:"requests" toml:"requests"`
	Limits              map[string]string            `json:"limits" yaml:"limits" toml:"limits"`
	Environment         map[string]string            `json:"environment" yaml:"environment" toml:"environment"`
	Dispatcher          ExecutionClientConfig        `json:"dispatcher" yaml:"dispatcher" toml:"dispatcher"`
	// SandboxNamespace is where OpenSandbox creates Talgent's sandboxes.
	SandboxNamespace string `json:"sandbox-namespace" yaml:"sandbox-namespace" toml:"sandbox-namespace"`
	// SandboxCreationTimeout must equal the OpenSandbox server's sandbox
	// creation timeout (its sandbox_create_timeout_seconds); a create waits a
	// little longer for its answer. Empty is five minutes, the deployed
	// server's setting.
	SandboxCreationTimeout Duration `json:"sandbox-creation-timeout" yaml:"sandbox-creation-timeout" toml:"sandbox-creation-timeout"`
	// Lease is how long each sandbox lives unless renewed, and how much of
	// its lease remains when it is renewed.
	Lease ExecutionLeaseConfig `json:"lease" yaml:"lease" toml:"lease"`
}

// ExecutionLeaseConfig leases every sandbox: it expires after Duration unless
// renewed, and a wanted one is renewed once less than RenewalThreshold
// remains. They default to two hours and one hour.
type ExecutionLeaseConfig struct {
	Duration         Duration `json:"duration" yaml:"duration" toml:"duration"`
	RenewalThreshold Duration `json:"renewal-threshold" yaml:"renewal-threshold" toml:"renewal-threshold"`
}

const (
	defaultLeaseDuration         = 2 * time.Hour
	defaultLeaseRenewalThreshold = time.Hour
)

// terms are the configured lease terms, defaults filling what is unset;
// Sandboxes validates them.
func (c ExecutionLeaseConfig) terms() domain.LeaseTerms {
	terms := domain.LeaseTerms{Duration: c.Duration.Duration(), RenewalThreshold: c.RenewalThreshold.Duration()}
	if terms.Duration == 0 {
		terms.Duration = defaultLeaseDuration
	}
	if terms.RenewalThreshold == 0 {
		terms.RenewalThreshold = defaultLeaseRenewalThreshold
	}
	return terms
}

// defaultServerCreationTimeout is the sandbox creation timeout the deployed
// OpenSandbox server is configured with (deploy/opensandbox/server.yaml).
const defaultServerCreationTimeout = 5 * time.Minute

// creationAnswerMargin is how much longer than the server's creation timeout
// a create waits for its answer, so the server's own failure answer, sent
// once it deleted the sandbox, still arrives.
const creationAnswerMargin = 30 * time.Second

// managedCreationWait is how long a Managed Computer's opening of a Work's
// directory can still take effect after its submission: one relayed command,
// bounded at a few seconds, with a margin.
const managedCreationWait = domain.CreationWait(30 * time.Second)

// creationTimeout is the server's sandbox creation timeout, its default
// unless configured.
func (cfg ExecutionConfig) creationTimeout() time.Duration {
	if timeout := cfg.SandboxCreationTimeout.Duration(); timeout != 0 {
		return timeout
	}
	return defaultServerCreationTimeout
}

// creationWait is how long after its submission a creation can still produce
// a sandbox: a little longer than the server's creation timeout, so the
// server's own failure answer still arrives.
func (cfg ExecutionConfig) creationWait() domain.CreationWait {
	return domain.CreationWait(cfg.creationTimeout() + creationAnswerMargin)
}

func (cfg ExecutionConfig) Validate() error {
	// A create's answer only matters within the Startup Deadline.
	if cfg.SandboxCreationTimeout.Duration() < 0 || cfg.creationWait().Validate() != nil {
		return oops.New("agent: the sandbox creation timeout must not be negative and must leave room within the Startup Deadline")
	}
	if err := cfg.Native.Validate(); err != nil {
		return err
	}
	if err := cfg.Dispatcher.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.SandboxNamespace) == "" {
		return oops.New("agent: sandbox namespace is required")
	}
	if _, err := execution.ParseSandboxNetworks(cfg.EnterpriseNetworks, cfg.ClusterNetworks); err != nil {
		return err
	}
	return cfg.OpenSandbox.Validate()
}

func newExecutionSandboxes(cfg ExecutionConfig, client *sdk.LifecycleClient, cluster kubernetes.Interface, models command.PlatformCatalogPort) (*execution.Sandboxes, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	pods, err := execution.NewSandboxPods(cluster, cfg.SandboxNamespace)
	if err != nil {
		return nil, err
	}
	networks, err := execution.ParseSandboxNetworks(cfg.EnterpriseNetworks, cfg.ClusterNetworks)
	if err != nil {
		return nil, err
	}
	resources := corev1.ResourceRequirements{Requests: corev1.ResourceList{}, Limits: corev1.ResourceList{}}
	for name, value := range cfg.Requests {
		quantity, err := resource.ParseQuantity(value)
		if err != nil {
			return nil, oops.With("operation", "sandbox.requests", "resource", name).Wrap(err)
		}
		resources.Requests[corev1.ResourceName(name)] = quantity
	}
	for name, value := range cfg.Limits {
		quantity, err := resource.ParseQuantity(value)
		if err != nil {
			return nil, oops.With("operation", "sandbox.limits", "resource", name).Wrap(err)
		}
		resources.Limits[corev1.ResourceName(name)] = quantity
	}
	return execution.NewSandboxes(client, pods, execution.SandboxConfig{CreationTimeout: cfg.creationTimeout(), CreationWait: cfg.creationWait(), Image: cfg.Image, Resources: resources, Environment: cfg.Environment, Models: models, Networks: networks, NetworkDeny: cfg.NetworkDeny, NetworkAllow: cfg.NetworkAllow, Lease: cfg.Lease.terms()})
}

// ExecutionModule realizes Agent's executions in sandboxes and on Managed
// Computers. It requires the cluster's clients, which the process composes
// from internal/pkg/kubernetes's Module.
var ExecutionModule = fx.Module("agent.execution-integration",
	database.Bind("execution"),
	fx.Provide(
		// Model Templates and Model Configurations are platform data read
		// from the deployment's configuration.
		fx.Annotate(func(cfg ExecutionConfig) (*platformcatalog.Catalog, error) {
			return platformcatalog.Load(cfg.Models)
		}, fx.As(new(command.PlatformCatalogPort))),
		newModelConfigurations,
		// Every sandbox is created to expire under these terms, and each
		// execution decides its renewals under them.
		func(cfg ExecutionConfig) domain.LeaseTerms { return cfg.Lease.terms() },
		// Each creation's deadline is counted under its realization's wait;
		// a Cloud create is waited for under the same wait.
		func(cfg ExecutionConfig) domain.CreationWaits {
			return domain.CreationWaits{Cloud: cfg.creationWait(), Managed: managedCreationWait}
		},
		newExecutionSandboxes,
		newExecutionLifecycle,
		func(locks *database.AdvisoryLocks, db *jimuxorm.DB, client *sdk.LifecycleClient, models command.PlatformCatalogPort, cfg ExecutionConfig) (*execution.SandboxCredentials, error) {
			return execution.NewSandboxCredentials(locks, db, client, models, http.DefaultClient, cfg.CredentialTransport)
		},
		newManagedEnvironment,
		func(db *jimuxorm.DB, s *execution.Sandboxes, credentials *execution.SandboxCredentials, cfg ExecutionConfig, updates *workStateUpdates, managed *execution.ManagedEnvironment) *execution.Provisioning {
			p := execution.NewProvisioning(db, s, credentials, cfg.Native, time.Now, managed)
			p.ProgressCommitted = updates.publish
			return p
		},
		func(p *execution.Provisioning, credentials *execution.SandboxCredentials, cfg ExecutionConfig) (*execution.NativeConnections, error) {
			return execution.NewNativeConnections(p, credentials, http.DefaultClient, cfg.Dispatcher.Address, cfg.Dispatcher.Token)
		},
		fx.Annotate(newDispatcherControl, fx.As(fx.Self()), fx.As(new(command.DispatcherPort))),
	),
	fx.Invoke(registerManagedTelemetry),
	environmentRecoveryOptions,
	RecoveryModule,
)

func (c ExecutionClientConfig) validate() error {
	u, err := url.Parse(c.Address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.TrimSpace(c.Token) == "" {
		return oops.New("agent: authenticated HTTP(S) execution endpoint required")
	}
	return nil
}

func newDispatcherControl(client *http.Client, cfg ExecutionConfig) (*execution.DispatcherControl, error) {
	if client == nil {
		return nil, oops.New("agent: execution HTTP client required")
	}
	if err := cfg.Dispatcher.validate(); err != nil {
		return nil, err
	}
	return execution.NewDispatcherControl(client, cfg.Dispatcher.Address, cfg.Dispatcher.Token), nil
}

// relayResponseTimeout bounds the wait for the relay's response headers; a
// file read's body is bounded per read by the Managed realization.
const relayResponseTimeout = 30 * time.Second

// relayClient reaches the relay, which serves HTTP/1.1 and WebSocket upgrades
// as execd does; a stalled relay never holds a call open.
func relayClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = relayResponseTimeout
	return &http.Client{Transport: transport}
}

// newManagedEnvironment is the Managed realization, nil without Managed
// Computers.
func newManagedEnvironment(db *jimuxorm.DB, machines *execution.ManagedComputers, models command.PlatformCatalogPort, sessions domain.AgentWorkRepository) (*execution.ManagedEnvironment, error) {
	if machines == nil {
		return nil, nil
	}
	return execution.NewManagedEnvironment(db, machines, models, sessions)
}

// registerManagedTelemetry takes the telemetry of Works on Managed Computers,
// attributes it to each run and forwards it to the OTel Collector; nothing
// without Managed Computers.
func registerManagedTelemetry(server connectrpc.Server, attributions query.ExecutionQueryRepository, managed *execution.ManagedEnvironment, cfg ComputerConfig, logger *slog.Logger) error {
	if managed == nil {
		return nil
	}
	collector, err := telemetryingest.NewCollector(http.DefaultClient, cfg.TelemetryCollectorAddress)
	if err != nil {
		return err
	}
	telemetryingest.Register(server, attributions, collector, logger)
	return nil
}

func newExecutionLifecycle(cfg ExecutionConfig) (*sdk.LifecycleClient, error) {
	// OpenSandbox serves HTTP/1.1; internal RPC H2C cannot call it.
	return opensandbox.NewLifecycleClient(http.DefaultClient, cfg.OpenSandbox)
}
