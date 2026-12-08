//go:build integration

package execution

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/sealing/sealingtest"

	"github.com/talgent-work/workbench/internal/pkg/database"

	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure"
	"github.com/talgent-work/workbench/internal/testsupport/authorizationcatalogtest"
	"github.com/talgent-work/workbench/internal/testsupport/mysqltest"
)

// Only the external compute/credential-management provider is controlled;
// Agent persistence, provisioning, credential delivery and the reconciliation
// of each AgentExecution are real. No case using it reaches Dispatcher, so
// Dispatcher is a server that fails the case on any call instead of a running
// replica holding the shared Redis.
type nativeWorkLifecycleFixture struct {
	db          *xorm.Engine
	works       *infrastructure.AgentWorkRepository
	definitions *infrastructure.AgentDefinitionRepository
	// agentID is the lifecycle owner's own definition, which every Work here
	// is of, once the first was created.
	agentID      string
	provisioning *Provisioning
	connections  *NativeConnections
	executions   *AgentExecutionRepository
	reconcile    *command.ReconcileExecutionHandler
	// services supplies every delivery's service credentials.
	services     *swappableServices
	coordination *command.ExecutionCoordination
	external     *lifecycleFixture
	// readings are the processes Dispatcher reads, by Work.
	readings *streamReadings
}

// streamReadings is Dispatcher's stream ownership, set by the case.
type streamReadings struct {
	mu   sync.Mutex
	read map[string]StreamReading
}

func (s *streamReadings) set(workID string, reading StreamReading) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.read == nil {
		s.read = map[string]StreamReading{}
	}
	s.read[workID] = reading
}

func (s *streamReadings) Reading(_ context.Context, workID string) (StreamReading, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reading, found := s.read[workID]
	return reading, found, nil
}

func newNativeWorkLifecycle(t *testing.T, ctx context.Context) *nativeWorkLifecycleFixture {
	t.Helper()
	db, err := xorm.NewEngine("mysql", mysqltest.Database(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	jdb, err := jimuxorm.New(db)
	require.NoError(t, err)
	works := infrastructure.NewAgentWorkRepository(jdb, time.Now)
	definitions := infrastructure.NewAgentDefinitionRepository(jdb, time.Now)
	dispatchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected Dispatcher call %s", r.URL.Path)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(dispatchServer.Close)
	provider, _, external := sandboxClient(t)
	credentials, err := NewSandboxCredentials(database.NewAdvisoryLocks(db.DB().DB), jdb, provider.client, provider.config.Models, http.DefaultClient, "encrypted-network")
	require.NoError(t, err)
	policy, err := provider.networkPolicy(ctx)
	require.NoError(t, err)
	external.vault.policy = policy
	provisioning := NewProvisioning(jdb, provider, credentials, NativeLaunchConfig{Binary: "claude"}, time.Now, nil)
	connections, err := NewNativeConnections(provisioning, credentials, dispatchServer.Client(), dispatchServer.URL, "lifecycle-control")
	require.NoError(t, err)
	readings := &streamReadings{}
	environment, err := NewExecutionEnvironment(provisioning, connections, readings, nil)
	require.NoError(t, err)
	executions := NewAgentExecutionRepository(jdb, sealingtest.Sealer(), time.Now)
	harness := commandtest.NewHarness()
	computers := &cloudDesks{}
	services := &swappableServices{current: authorizationcatalogtest.NoServices{}}
	supplies := command.NewEnvironmentSupplies(authorizationcatalogtest.NoRepositories{}, services, directoryMounts{root: t.TempDir()}, &commandtest.Accounts{})
	return &nativeWorkLifecycleFixture{
		db: db, works: works, definitions: definitions, provisioning: provisioning, connections: connections, external: external, executions: executions, readings: readings, services: services,
		reconcile:    command.NewReconcileExecutionHandler(time.Now, fixtureLease, fixtureCreationWaits, executions, environment, harness, computers, supplies, commandtest.NewTransactions()),
		coordination: command.NewExecutionCoordination(time.Now, works, definitions, &commandtest.PersonalVariables{}, executions, computers, harness, commandtest.NewTransactions()),
	}
}

// fixtureCloudID is the Cloud every fixture Work is admitted on.
const fixtureCloudID = "01a19bc3-075a-7c57-b42b-7fdf73b611ed"

// cloudDesks describes every Computer as a Cloud whose Desks are seated at
// once, and records the Desks that left.
type cloudDesks struct {
	cloudComputers
	mu   sync.Mutex
	left []string
}

func (*cloudDesks) DeskSeated(context.Context, string) (time.Time, bool, error) {
	return time.Time{}, true, nil
}

func (c *cloudDesks) LeaveDesk(_ context.Context, deskID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.left = append(c.left, deskID)
	return nil
}

func (c *cloudDesks) departures() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.left...)
}

// createWithAuthorization registers a Work admitted on the Cloud with the
// authorization it uses, begins its start's execution as the Policies would,
// and submits its environment's creation as the execution's long step does.
func (f *nativeWorkLifecycleFixture) createWithAuthorization(t *testing.T, ctx context.Context, snapshot domain.CapabilitySnapshot, authorization domain.WorkAuthorizationInput) (*domain.AgentWork, string) {
	t.Helper()
	snapshot.Connectors = request().Capabilities.Connectors
	if f.agentID == "" {
		created, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"owner"}, Purpose: "work", AgentName: "Native lifecycle", UsageScope: domain.UsageScope{Kind: "employee", Reference: "lifecycle-owner"}})
		require.NoError(t, err)
		require.NoError(t, f.definitions.Save(ctx, created))
		f.agentID = created.ID
	}
	definition, err := f.definitions.Get(ctx, f.agentID)
	require.NoError(t, err)
	work, err := domain.NewAgentWork(domain.WorkInput{WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: uuid.NewString()}, WorkModel: domain.WorkModelSelection{ConfigurationID: "default"}, StartedBy: "lifecycle-owner", ID: uuid.NewString(), AgentID: definition.ID, RepresentedPerson: definition.RepresentedPerson(), WorkLayout: domain.DefaultWorkLayout(), Capabilities: snapshot, AuthorizationInput: authorization}, domain.StartAdmission{AdmittedAt: time.Now(), AgentID: definition.ID, DefinitionAdmitted: true, Seat: domain.ComputerSeat{ComputerID: fixtureCloudID, Kind: domain.ComputerCloud, DeskID: "desk-" + uuid.NewString()}, ModelConfigurationProvided: true})
	require.NoError(t, err)
	startID := uuid.NewString()
	work.DefinitionVersion = definition.Version
	require.NoError(t, f.works.Save(ctx, work))
	require.NoError(t, f.coordination.BeginExecution(ctx, work.ID))
	run, err := f.executions.Latest(ctx, work.ID)
	require.NoError(t, err)
	long, err := f.reconcile.Reconcile(ctx, run.ID)
	require.NoError(t, err)
	require.True(t, long, "the creation's submission is due")
	require.NoError(t, f.reconcile.RunLongStep(ctx, run.ID))
	return work, startID
}

// run launches the Work's bound execution as the process processID that
// Dispatcher reads, its credentials delivered.
func (f *nativeWorkLifecycleFixture) run(t *testing.T, ctx context.Context, workID, processID string) *domain.AgentExecution {
	t.Helper()
	run, err := f.executions.Latest(ctx, workID)
	require.NoError(t, err)
	require.NotEmpty(t, run.Environment, "the execution bound its created environment")
	run.RecordCredentialDelivery(domain.CredentialDelivery{ExpiresAt: time.Now().Add(time.Hour)})
	_, err = run.RecordPreparation(domain.PreparationReport{})
	require.NoError(t, err)
	_, err = run.RecordLaunch(domain.HarnessLaunch{ProcessID: processID})
	require.NoError(t, err)
	require.NoError(t, f.executions.Save(ctx, run))
	// Dispatcher reads it at the endpoint the sandbox exposes.
	f.readings.set(workID, StreamReading{ProcessID: processID, Endpoint: "http://" + f.external.endpoint})
	run, err = f.executions.Get(ctx, run.ID)
	require.NoError(t, err)
	return run
}

// swappableServices is the service credential supply a scenario replaces,
// which every delivery of the fixture asks.
type swappableServices struct{ current command.ServiceSupply }

func (s *swappableServices) Resolve(ctx context.Context, owner, workID string, requirements []command.ServiceRequirement) (command.ServiceAccessResult, error) {
	return s.current.Resolve(ctx, owner, workID, requirements)
}
