// Package computer composes the Computer Bounded Context: every place a Work
// runs, the Clouds the platform operates and the Managed Computers people
// register, and the Desks their runs hold.
package computer

import (
	"context"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/logging"
	"github.com/go-jimu/components/transaction"
	"github.com/google/uuid"
	"github.com/samber/oops"
	"go.uber.org/fx"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/client-go/kubernetes"

	"github.com/talgent-work/contracts/gen/go/computer/private/v1/computerprivatev1connect"
	"github.com/talgent-work/contracts/gen/go/computer/public/v1/computerpublicv1connect"
	"github.com/talgent-work/workbench/internal/business/computer/application"
	"github.com/talgent-work/workbench/internal/business/computer/domain"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure/cluster"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure/registration"
	transport "github.com/talgent-work/workbench/internal/business/computer/transport/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/authn"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// Database is the Workbench core's MySQL engine, holding Computers and Desks.
const Database = "workbench"

// Config is Computer's trusted deployment configuration.
type Config struct {
	// ControlToken admits Agent to the admission contract.
	ControlToken string `json:"control-token" yaml:"control-token" toml:"control-token"`
	// Cloud is this cluster's Cloud.
	Cloud CloudConfig `json:"cloud" yaml:"cloud" toml:"cloud"`
	// VerificationURI is the browser page where a person approves a
	// registration's user code.
	VerificationURI string `json:"verification-uri" yaml:"verification-uri" toml:"verification-uri"`
	// MinimumVersion is the oldest Talgent Computer release, X.Y.Z, a Managed
	// Computer may take a run on; empty admits every release.
	MinimumVersion string `json:"minimum-version" yaml:"minimum-version" toml:"minimum-version"`
}

// Validate refuses a configuration Computer cannot start with: the control
// token, an absolute verification URI, the Cloud's identity, namespace and
// run demand are required; the minimum version is X.Y.Z or empty.
func (c Config) Validate() error {
	if strings.TrimSpace(c.ControlToken) == "" {
		return oops.New("computer: control token is required")
	}
	if _, err := c.verificationURI(); err != nil {
		return err
	}
	if c.MinimumVersion != "" && !minimumVersion.MatchString(c.MinimumVersion) {
		return oops.New("computer: the minimum version must be X.Y.Z or empty")
	}
	if strings.TrimSpace(c.Cloud.Namespace) == "" {
		return oops.New("computer: the Cloud's namespace is required")
	}
	_, _, err := c.Cloud.cloud()
	return err
}

func (c Config) verificationURI() (string, error) {
	verification, err := url.Parse(c.VerificationURI)
	if err != nil || verification.Scheme != "https" && verification.Scheme != "http" || verification.Host == "" {
		return "", oops.New("computer: an absolute verification URI is required")
	}
	return verification.String(), nil
}

// minimumVersion is a platform release as Auto Tag numbers it, without its v.
var minimumVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// CloudConfig is this cluster's Cloud as the platform sets it.
type CloudConfig struct {
	// ID is the Cloud's fixed identity, a UUID; Works keep it for good.
	ID   string `json:"id" yaml:"id" toml:"id"`
	Name string `json:"name" yaml:"name" toml:"name"`
	// Namespace and QuotaName locate the cluster's execution quota, in the
	// namespace where sandboxes run and which holds only them. The quota is
	// the Cloud's Capacity: the platform sets it there alone.
	Namespace string `json:"namespace" yaml:"namespace" toml:"namespace"`
	QuotaName string `json:"quota-name" yaml:"quota-name" toml:"quota-name"`
	// Demand is everything the quota charges for one run's Pod; its requests
	// are the room one run takes.
	Demand map[string]string `json:"demand" yaml:"demand" toml:"demand"`
}

func (c CloudConfig) cloud() (application.Cloud, corev1.ResourceList, error) {
	if uuid.Validate(c.ID) != nil || strings.TrimSpace(c.Name) == "" {
		return application.Cloud{}, nil, oops.New("computer: the Cloud needs a UUID identity and a name")
	}
	demand, err := quantities(c.Demand, "demand")
	if err != nil {
		return application.Cloud{}, nil, err
	}
	cpu, memory := demand[corev1.ResourceRequestsCPU], demand[corev1.ResourceRequestsMemory]
	return application.Cloud{
		ID: c.ID, Name: c.Name,
		RunDemand: domain.Room{MilliCPU: cpu.MilliValue(), MemoryBytes: memory.Value(), Desks: 1},
	}, demand, nil
}

func quantities(raw map[string]string, what string) (corev1.ResourceList, error) {
	list := make(corev1.ResourceList, len(raw))
	for name, value := range raw {
		quantity, err := resource.ParseQuantity(value)
		if err != nil {
			return nil, oops.With("resource", name).Wrapf(err, "computer: invalid Cloud %s", what)
		}
		list[corev1.ResourceName(name)] = quantity
	}
	for _, key := range []corev1.ResourceName{corev1.ResourceRequestsCPU, corev1.ResourceRequestsMemory} {
		if quantity, ok := list[key]; !ok || quantity.Sign() <= 0 {
			return nil, oops.Errorf("computer: positive Cloud %s %s is required", what, key)
		}
	}
	return list, nil
}

// Context names Computer's records in the Workbench database: its Outbox
// records live in computer_outbox_records.
const Context = "computer"

var Module = fx.Module("business.computer",
	database.Bind(Database),
	eventbus.Outbox(Context),
	// Every message Computer publishes leaves through its Outbox.
	fx.Invoke(publication.Bind),
	fx.Provide(
		fx.Private,
		func() func() time.Time { return time.Now },
		infrastructure.NewComputerRepository,
		infrastructure.NewDeskRepository,
		infrastructure.NewQueries,
		registration.NewStore,
		infrastructure.NewGatewayConnections,
		newApplication,
	),
	fx.Invoke(ensureCloud, registerHandlers, bindEventHandlers),
	fx.Provide(fx.Annotate(presenceSweeping, fx.ResultTags(runtimes.Tag))),
)

type dependencies struct {
	fx.In
	Transactions  transaction.Transactor
	Computers     *infrastructure.ComputerRepository
	Desks         *infrastructure.DeskRepository
	Queries       *infrastructure.Queries
	Registrations *registration.Store
	Connections   *infrastructure.GatewayConnections
	Client        kubernetes.Interface
	Events        event.Dispatcher
	Config        Config
	Now           func() time.Time
	Logger        *slog.Logger
}

func newApplication(deps dependencies) (*application.Application, error) {
	config, client := deps.Config, deps.Client
	if err := config.Validate(); err != nil {
		return nil, err
	}
	cloud, demand, err := config.Cloud.cloud()
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, oops.New("computer: the Cloud's Kubernetes client is required")
	}
	quota, err := cluster.NewQuota(client.CoreV1().ResourceQuotas(config.Cloud.Namespace), config.Cloud.QuotaName, demand)
	if err != nil {
		return nil, err
	}
	return application.NewApplication(application.Dependencies{
		Computers: deps.Computers, Desks: deps.Desks, Transactions: deps.Transactions, CloudCapacity: quota, Queries: deps.Queries,
		Registrations: deps.Registrations, Connections: deps.Connections, Cloud: cloud, MinimumVersion: config.MinimumVersion,
		Events: deps.Events, Now: deps.Now, Logger: deps.Logger,
	}), nil
}

// presenceSweep is how often a replica looks for Managed Computers whose
// connection ended without a report; any replica may sweep.
const presenceSweep = 30 * time.Second

// presenceSweeping records the loss of reach a Gateway replica could not
// report, every presenceSweep, as one of Computer's runtimes; a failed sweep
// is logged and the next one tries again.
func presenceSweeping(app *application.Application, logger *slog.Logger) runtimes.Runtime {
	return runtimes.Every("computer.presence-sweep", runtimes.Background, presenceSweep, func(ctx context.Context) {
		if lost, err := app.SweepPresence(ctx); err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "computer: presence sweep failed", logging.Error(err), slog.Int("lost", lost))
		}
	})
}

// ensureCloud registers this cluster's Cloud before anything is admitted.
func ensureCloud(lc fx.Lifecycle, app *application.Application) {
	lc.Append(fx.Hook{OnStart: app.EnsureCloud})
}

func registerHandlers(server connectrpc.Server, app *application.Application, config Config) error {
	verification, err := config.verificationURI()
	if err != nil {
		return err
	}
	server.Register(func(private *connect.Server) {
		computerprivatev1connect.RegisterAdmissionServiceHandler(private, transport.NewAdmissionHandler(app, config.ControlToken))
		computerprivatev1connect.RegisterConnectionServiceHandler(private, transport.NewConnectionHandler(app, config.ControlToken))
	})
	server.Register(func(public *connect.Server) {
		computerpublicv1connect.RegisterRegistrationServiceHandler(public, transport.NewRegistrationHandler(app, verification))
		computerpublicv1connect.RegisterComputerServiceHandler(public, transport.NewComputerHandler(app))
	}, connectrpc.WithInterceptors(authn.NewPrincipalInterceptor()))
	return nil
}
