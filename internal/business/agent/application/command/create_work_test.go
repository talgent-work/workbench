package command_test

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/talgent-work/workbench/internal/business/agent/application/access"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/application/command/commandtest"
	agentquery "github.com/talgent-work/workbench/internal/business/agent/application/query"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/testsupport/authorizationcatalogtest"
	"github.com/talgent-work/workbench/internal/testsupport/connectorcatalogtest"
)

func TestSessionUsesAuthorizedReferencesAndCapturedCapabilities(t *testing.T) {
	agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"caller"}, AgentName: "Fixture Agent", Purpose: "work", UsageScope: domain.UsageScope{Kind: "employee", Reference: "employee"}, Capabilities: domain.CapabilityConfiguration{Prompt: "Original"}})
	require.NoError(t, err)
	store := &sessionStore{}
	handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store, agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}}), commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}})), commandtest.NewTransactions())
	id, err := handler.Handle(context.Background(), command.CreateWork{RequestID: uuid.NewString(), SubjectID: "caller", AgentID: agent.ID, WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: "case-a"}})
	require.NoError(t, err)
	require.Equal(t, id, store.session.ID)
	require.Equal(t, "caller", store.subject)
	require.Equal(t, domain.ClaudeCode.ID, store.session.AgentHarnessReference)
	require.Equal(t, "employee", store.session.RepresentedPerson)
	require.NoError(t, agent.ChangeCapabilities(domain.CapabilityConfiguration{Prompt: "Changed"}, agent.WorkDefaults.StartupAgent))
	require.Equal(t, "Original", store.session.CapabilitySnapshot.Prompt)
}

func TestWorkModelDefaultAndSelectionApplyToEveryPurpose(t *testing.T) {
	configured := domain.WorkModelSelection{ConfigurationID: "deployment-default"}
	explicit := domain.WorkModelSelection{ConfigurationID: "selected-model"}
	for _, purpose := range []string{"work", "project_coordination", "caller-defined"} {
		for _, selected := range []domain.WorkModelSelection{{}, explicit} {
			t.Run(purpose+"/"+selected.ConfigurationID, func(t *testing.T) {
				agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"caller"},
					Purpose: purpose, UsageScope: domain.UsageScope{Kind: "project", Reference: "project"},
				})
				require.NoError(t, err)
				store := &sessionStore{}
				input := command.CreateWork{RequestID: uuid.NewString(), AgentID: agent.ID, SubjectID: "caller", WorkModel: selected, WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "project", ID: "project"}}
				handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store, agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: configured, DefaultThinkingLevel: "high"}, agentquery.WorkModelOption{Selection: explicit, DefaultThinkingLevel: "low"}), commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: configured, DefaultThinkingLevel: "high"}, agentquery.WorkModelOption{Selection: explicit, DefaultThinkingLevel: "low"})), commandtest.NewTransactions())
				id, err := handler.Handle(t.Context(), input)
				require.NoError(t, err)
				want := selected
				if want == (domain.WorkModelSelection{}) {
					want = configured
				}
				require.Equal(t, want, store.session.WorkModel)
				wantLevel := "low"
				if selected == (domain.WorkModelSelection{}) {
					wantLevel = "high"
				}
				require.Equal(t, wantLevel, store.session.ThinkingLevel)
				input.WorkModel = domain.WorkModelSelection{ConfigurationID: "changed"}
				repeated, err := handler.Handle(t.Context(), input)
				require.NoError(t, err)
				require.Equal(t, id, repeated, "a repeated request identity returns the Work it created")
				require.Equal(t, want, store.session.WorkModel, "a repeat changes nothing of its Work")
				input.RequestID = uuid.NewString()
				reused, err := handler.Handle(t.Context(), input)
				require.NoError(t, err)
				require.Equal(t, id, reused)
				require.Equal(t, wantLevel, store.session.ThinkingLevel)
				require.Equal(t, want, store.session.WorkModel, "reuse retains the original model for every purpose")
			})
		}
	}
}

type agentStore struct{ agent *domain.AgentDefinition }

func (s agentStore) Get(context.Context, string) (*domain.AgentDefinition, error) {
	return s.agent, nil
}
func (agentStore) Save(context.Context, *domain.AgentDefinition) error { return nil }

type sessionStore struct {
	feedbackSessionStore
	session       *domain.AgentWork
	subject       string
	registrations int
}

// preparation answers a first-start request for the Work the store holds.
func (s *sessionStore) preparation(models agentquery.ModelConfigurations) *command.PrepareWorkExecutionHandler {
	return command.NewPrepareWorkExecutionHandler(s, s, models)
}

func (s *sessionStore) Get(_ context.Context, id string) (*domain.AgentWork, error) {
	return s.LocateWork(context.Background(), id)
}

// Save registers a new Work for its starter, or updates the held one.
func (s *sessionStore) Save(_ context.Context, session *domain.AgentWork) error {
	if err := s.failCommit(); err != nil {
		return err
	}
	if session.Version == 0 {
		if s.session != nil && s.session.ID == session.ID {
			return domain.ErrConcurrentModification
		}
		s.subject = session.StartedBy
		s.registrations++
		session.Version = 1
	}
	s.session = session
	return s.loseAnswer()
}

func (s *sessionStore) LocateWork(_ context.Context, workID string) (*domain.AgentWork, error) {
	if s.session != nil && s.session.ID == workID {
		return s.session, nil
	}
	return nil, domain.ErrWorkNotFound
}

func (s *sessionStore) FindByWorkKey(_ context.Context, agentID string, key domain.WorkKey) (*domain.AgentWork, error) {
	if s.session != nil && s.session.AgentID == agentID && s.session.WorkKey == key {
		return s.session, nil
	}
	return nil, nil
}
func (s *sessionStore) AuthorizeWork(_ context.Context, subject, sessionID string) error {
	if s.session == nil || s.session.ID != sessionID || s.subject != subject {
		return access.ErrAccessDenied
	}
	return nil
}

func TestWorkCreationRejectsUnavailableModelBeforeRegistration(t *testing.T) {
	for _, purpose := range []string{"work", "project_coordination", "caller-defined"} {
		t.Run(purpose, func(t *testing.T) {
			agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"caller"}, Purpose: purpose, UsageScope: domain.UsageScope{Kind: "project", Reference: "project"}})
			require.NoError(t, err)
			store := &sessionStore{}
			handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store, agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}}), commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}})), commandtest.NewTransactions())
			_, err = handler.Handle(t.Context(), command.CreateWork{WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: "case"}, RequestID: uuid.NewString(), AgentID: agent.ID, SubjectID: "caller", WorkModel: domain.WorkModelSelection{ConfigurationID: "unavailable"}})
			require.ErrorIs(t, err, domain.ErrModelConfigurationWithdrawn)
			_, err = handler.Handle(t.Context(), command.CreateWork{WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: "case"}, AgentID: agent.ID, SubjectID: "caller", WorkModel: domain.WorkModelSelection{ConfigurationID: "unavailable"}, InitialExecution: &command.PrepareWorkExecution{RequestID: uuid.NewString(), WorkBranch: "talgent/TAL-1", Input: command.ExecutionInput{ID: uuid.NewString(), Text: "Do the work"}, ThinkingLevel: "high"}})
			require.ErrorIs(t, err, domain.ErrModelConfigurationWithdrawn, "the withdrawal is the reason even when a thinking level is requested")
			require.Nil(t, store.session, "a Model Configuration that is not provided establishes no Work")
			down := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store, agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}}), commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), computersDown{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}})), commandtest.NewTransactions())
			_, err = down.Handle(t.Context(), command.CreateWork{WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: "case"}, RequestID: uuid.NewString(), AgentID: agent.ID, SubjectID: "caller", WorkModel: domain.WorkModelSelection{ConfigurationID: "unavailable"}})
			require.ErrorIs(t, err, domain.ErrModelConfigurationWithdrawn, "the withdrawal is the reason even while Computer is unavailable")
		})
	}
}

// computersDown is Computer while it cannot list usable Computers.
type computersDown struct{ capacityCheck }

func (computersDown) ListUsableComputers(context.Context, string) ([]command.UsableComputer, error) {
	return nil, errors.New("computer unavailable")
}

func TestInitialThinkingLevelUsesRetainedWorkModel(t *testing.T) {
	configured := domain.WorkModelSelection{ConfigurationID: "original"}
	other := domain.WorkModelSelection{ConfigurationID: "other"}
	agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"caller"}, Purpose: "caller-defined", UsageScope: domain.UsageScope{Kind: "project", Reference: "project"}})
	require.NoError(t, err)
	store := &sessionStore{}
	handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store, agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: configured, ThinkingLevels: []string{"low"}}, agentquery.WorkModelOption{Selection: other, ThinkingLevels: []string{"high"}}), commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: configured, ThinkingLevels: []string{"low"}}, agentquery.WorkModelOption{Selection: other, ThinkingLevels: []string{"high"}})), commandtest.NewTransactions())
	input := command.CreateWork{AgentID: agent.ID, SubjectID: "caller", WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: "case"}, InitialExecution: &command.PrepareWorkExecution{RequestID: "01940000-0000-7000-8000-000000000370", WorkBranch: "talgent/" + "TAL-370", Input: command.ExecutionInput{ID: "01940000-0000-7000-8000-000000000371", Text: "Do the work"}, ThinkingLevel: "high"}}
	_, err = handler.Handle(t.Context(), input)
	require.ErrorIs(t, err, domain.ErrInvalidWork)
	require.Nil(t, store.session)
	_, err = handler.Handle(t.Context(), input)
	require.ErrorIs(t, err, domain.ErrInvalidWork, "a repeat of a refused request is refused again")
	require.Nil(t, store.session, "and creates nothing")
	input.InitialExecution.RequestID = uuid.NewString()
	input.InitialExecution.ThinkingLevel = "low"
	id, err := handler.Handle(t.Context(), input)
	require.NoError(t, err)
	retained := input
	input.WorkModel = other
	changed := *input.InitialExecution
	changed.RequestID, changed.ThinkingLevel = uuid.NewString(), "high"
	input.InitialExecution = &changed
	_, err = handler.Handle(t.Context(), input)
	require.ErrorIs(t, err, domain.ErrInvalidWork, "reusing the Subject's Work validates against its retained Work model, never reinterpreting it")
	require.Equal(t, "low", store.session.ThinkingLevel)
	reused, err := handler.Handle(t.Context(), retained)
	require.NoError(t, err)
	require.Equal(t, id, reused)
	require.Equal(t, configured, store.session.WorkModel)
}

type emptyPluginCatalog struct{ command.MarketplacePort }

func (emptyPluginCatalog) ListPersonalPlugins(context.Context, string) ([]domain.PersonalPlugin, error) {
	return nil, nil
}
func (emptyPluginCatalog) ResolvePlugin(context.Context, string, string) (domain.PluginRelease, error) {
	panic("unexpected catalog resolution")
}

func (emptyPluginCatalog) ReadConnectorSelection(context.Context, string) (command.ConnectorSelection, error) {
	return connectorcatalogtest.Selection(), nil
}

// A reused Work keeps the layout it located and the Agent Harness it chose:
// reuse neither compares nor replaces them.
func TestReusedWorkKeepsItsLocatedLayoutAndHarness(t *testing.T) {
	agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"caller"}, Purpose: "work", UsageScope: domain.UsageScope{Kind: "employee", Reference: "employee"}})
	require.NoError(t, err)
	store := &sessionStore{}
	configured := domain.WorkModelSelection{ConfigurationID: "deployment-default"}
	handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store, agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: configured, DefaultThinkingLevel: "high"}), commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: configured, DefaultThinkingLevel: "high"})), commandtest.NewTransactions())
	input := command.CreateWork{WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: "case"}, RequestID: uuid.NewString(), AgentID: agent.ID, SubjectID: "caller"}
	id, err := handler.Handle(t.Context(), input)
	require.NoError(t, err)
	first := store.session.LocatedLayout.Clone()
	agent.WorkLayout.Mounts = agent.WorkLayout.Mounts[:2]
	for _, harness := range []string{"another-harness", ""} {
		input.AgentHarness = harness
		input.RequestID = uuid.NewString()
		reused, err := handler.Handle(t.Context(), input)
		require.NoError(t, err)
		require.Equal(t, id, reused)
		require.Equal(t, first, store.session.LocatedLayout, "reuse neither compares nor replaces the located layout")
		require.Equal(t, domain.ClaudeCode.ID, store.session.AgentHarnessReference)
	}
}

// Exercise the application entry through the real Work to the execution port,
// so this contract does not depend on which internal step supplies attribution.
func TestWorkDerivesCommonTraceAttributionForEveryWorkKey(t *testing.T) {
	for _, kind := range []string{"case", "project", "review"} {
		for _, extensions := range []bool{false, true} {
			name := string(kind) + "/without-extensions"
			if extensions {
				name = string(kind) + "/with-extensions"
			}
			t.Run(name, func(t *testing.T) {
				agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"caller"}, Purpose: "project_coordination",
					UsageScope: domain.UsageScope{Kind: "project", Reference: "project-a"}})
				require.NoError(t, err)
				request := command.CreateWork{RequestID: uuid.NewString(), SubjectID: "caller", AgentID: agent.ID,
					WorkCaller: domain.WorkCaller{Kind: "project", ID: "project-a"}, WorkKey: domain.WorkKey{Kind: kind, ID: "subject-1"}}
				if extensions {
					request.TraceAttributes = map[string]string{
						"talgent.work_caller": "project:wrong", "talgent.work_key": "case:wrong", "talgent.agent_id": "wrong-agent",
						"talgent.agent_work_id": "wrong-work", "talgent.runtime_purpose": "wrong-purpose",
						"talgent.subject_kind": "wrong-kind", "talgent.subject_id": "wrong-subject",
						"talgent.case_id": "wrong-case", "domain.case_id": "case-1", "talgent.user_id": "explicit-domain-user",
					}
				}
				original := maps.Clone(request.TraceAttributes)
				store := &sessionStore{}
				handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store,
					agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "default"}}),
					commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "default"}})), commandtest.NewTransactions())
				id, err := handler.Handle(t.Context(), request)
				require.NoError(t, err)
				attributes := store.session.LaunchSpecification().TraceAttributes
				require.Equal(t, id, attributes["talgent.agent_work_id"])
				require.Equal(t, agent.ID, attributes["talgent.agent_id"])
				require.Equal(t, "project:project-a", attributes["talgent.work_caller"])
				require.Equal(t, kind+":subject-1", attributes["talgent.work_key"])
				require.NotContains(t, attributes, "talgent.project_id", "the Work Caller replaced the Project attribute")
				require.Equal(t, "project_coordination", attributes["talgent.runtime_purpose"])
				// Agent derives no extension attribute from the Work Key; the
				// extension supplies its own, such as talgent.case_id.
				if extensions {
					require.Equal(t, "wrong-case", attributes["talgent.case_id"])
				} else {
					require.NotContains(t, attributes, "talgent.case_id")
				}
				if extensions {
					require.Equal(t, "case-1", attributes["domain.case_id"])
				}
				require.NotContains(t, attributes, "talgent.user_id", "a Work of an Agent representing no person has no person, whatever its caller supplies")
				require.Equal(t, original, request.TraceAttributes)

				// Continuation derives the same identity without sharing mutable maps
				// with either callers or a previous execution request.
				want := maps.Clone(attributes)
				if extensions {
					request.TraceAttributes["domain.case_id"] = "caller-change"
				}
				attributes["domain.case_id"] = "execution-change"
				work := store.session
				report(t, work, readyReport)
				require.NoError(t, work.Stop("stop-1", false))
				report(t, work, exitedReport)
				report(t, work, releasedReport)
				require.NoError(t, work.Resume(nextAdmission(agent.ID)))
				require.Equal(t, want, work.LaunchSpecification().TraceAttributes)
				report(t, work, func(workID string, start time.Time) domain.Event {
					return domain.ExecutionExited{WorkID: workID, StartAdmittedAt: start, Exit: domain.HarnessExit{ExitCode: 1, Reason: "startup failed"}}
				})
				report(t, work, releasedReport)
				require.Equal(t, domain.WorkFailed, work.State)
				require.NoError(t, work.Restart(nextAdmission(agent.ID)))
				require.Equal(t, want, work.LaunchSpecification().TraceAttributes)
			})
		}
	}
}

// A person's Agent's Works carry that person, the one their usage rolls up to,
// replacing any person the caller names.
func TestPersonsAgentAttributesItsWorksToThePerson(t *testing.T) {
	agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"employee"}, Purpose: "work",
		UsageScope: domain.UsageScope{Kind: "employee", Reference: "employee"}})
	require.NoError(t, err)
	store := &sessionStore{}
	handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store,
		agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "default"}}),
		commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "default"}})), commandtest.NewTransactions())
	_, err = handler.Handle(t.Context(), command.CreateWork{RequestID: uuid.NewString(), StartingUserID: "employee", SubjectID: "employee", AgentID: agent.ID, WorkCaller: domain.WorkCaller{Kind: domain.CallerKindPerson, ID: "employee"},
		TraceAttributes: map[string]string{"talgent.user_id": "someone-else"}})
	require.NoError(t, err)
	require.Equal(t, "employee", store.session.LaunchSpecification().TraceAttributes["talgent.user_id"])
}

// The Computer its starter chose is where the Work runs for good.
func TestAChosenComputerSeatsTheWork(t *testing.T) {
	agent, err := domain.NewAgentDefinition(domain.AgentDefinitionInput{Owners: []string{"caller"}, AgentName: "Fixture Agent", Purpose: "work", UsageScope: domain.UsageScope{Kind: "employee", Reference: "employee"}, Capabilities: domain.CapabilityConfiguration{Prompt: "Original"}})
	require.NoError(t, err)
	store := &sessionStore{}
	chosen := "01950000-0000-7000-8000-00000000c0de"
	handler := command.NewCreateWorkHandler(time.Now, domain.BuiltInPlugins{}, &commandtest.PersonalVariables{}, agentStore{agent}, store, store, agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}}), commandtest.StartCatalog(emptyPluginCatalog{}, authorizationcatalogtest.Empty{}), capacityCheck{others: []command.UsableComputer{{ID: chosen, Cloud: true}}}, store.preparation(agentquery.NewModelConfigurations(agentquery.WorkModelOption{Selection: domain.WorkModelSelection{ConfigurationID: "deployment-default"}})), commandtest.NewTransactions())
	_, err = handler.Handle(t.Context(), command.CreateWork{RequestID: uuid.NewString(), SubjectID: "caller", AgentID: agent.ID, WorkCaller: domain.WorkCaller{Kind: "project", ID: "project"}, WorkKey: domain.WorkKey{Kind: "case", ID: "case-a"}, ComputerID: chosen})
	require.NoError(t, err)
	require.Equal(t, chosen, store.session.ComputerID)
}
