package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-jimu/components/logging"
	"github.com/samber/oops"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	dispatcherprivatev1 "github.com/talgent-work/contracts/gen/go/dispatcher/private/v1"
	"github.com/talgent-work/contracts/gen/go/dispatcher/private/v1/dispatcherprivatev1connect"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/pkg/execd"
)

// NativeConnections realizes the steps an execution takes inside its bound
// environment: credential delivery and withdrawal, preparation, the Harness
// start, and handing the launched process to Dispatcher. It writes only the
// technical columns of the execution's record; the execution records each
// step's outcome. It never attaches to the native protocol or interprets
// Agent execution completion.
type NativeConnections struct {
	provisioning *Provisioning
	credentials  *SandboxCredentials
	http         *http.Client
	dispatcher   dispatcherprivatev1connect.ExecutionServiceClient
	token        string
}

func NewNativeConnections(provisioning *Provisioning, credentials *SandboxCredentials, client *http.Client, address, token string) (*NativeConnections, error) {
	if provisioning == nil || credentials == nil || client == nil || strings.TrimSpace(address) == "" || strings.TrimSpace(token) == "" {
		return nil, oops.New("agent: provisioning, HTTP client and authenticated Dispatcher endpoint are required")
	}
	return &NativeConnections{provisioning: provisioning, credentials: credentials, http: client, dispatcher: dispatcherprivatev1connect.NewExecutionServiceClient(connect.NewClient(connecthttp.NewTransport(client, address, connecthttp.WithReadMaxBytes(0)))), token: token}, nil
}

// resolve finds the execution's bound environment running through its
// authority; an environment not running now is an error of the step, whose
// loss the execution's observation decides.
func (n *NativeConnections) resolve(ctx context.Context, record executionRecord) (environment, error) {
	authority, err := n.provisioning.authority(record)
	if err != nil {
		return environment{}, err
	}
	box, state, err := authority.resolve(ctx, record, n.http)
	if err != nil {
		return environment{}, err
	}
	if state != environmentRunning {
		return environment{}, errEnvironmentNotRunning
	}
	return box, nil
}

// errEnvironmentNotRunning fails a step whose bound environment does not run
// now; the execution decides it again from its next observation.
var errEnvironmentNotRunning = errors.New("agent: the bound execution environment is not running")

// deliver delivers the Work's current credentials into the bound
// environment, or replaces those delivered before, and reports what it
// delivered. A first delivery that fails clears whatever it wrote. An
// authority that delivers none uses the machine's own.
func (n *NativeConnections) deliver(ctx context.Context, record executionRecord, supply command.CredentialSupply, redelivery bool, holding command.EnvironmentHolding) (domain.CredentialDelivery, error) {
	authority, err := n.provisioning.authority(record)
	if err != nil {
		return domain.CredentialDelivery{}, err
	}
	delivery, delivers := authority.(credentialDelivery)
	if !delivers {
		return domain.CredentialDelivery{}, nil
	}
	var delivered deliveredCredentials
	err = n.credentials.withLock(ctx, record.SandboxID, func() error {
		current, err := n.provisioning.current(ctx, record)
		if err != nil {
			return err
		}
		delivered, err = delivery.deliver(ctx, current, supply, redelivery, holding)
		if err != nil {
			if redelivery {
				return err
			}
			clear, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			return errors.Join(err, delivery.withdraw(clear, current))
		}
		return n.recordServiceAccess(ctx, current, delivered.Statuses)
	})
	if err != nil {
		return domain.CredentialDelivery{}, err
	}
	return domain.CredentialDelivery{Digest: delivered.ModelDigest, ExpiresAt: delivered.ExpiresAt}, nil
}

// serviceAccessRecord is one observed service access as the execution
// records it (agent_execution.service_access_json).
type serviceAccessRecord struct {
	Service string `json:"service"`
	Target  string `json:"target"`
	Plugin  string `json:"plugin,omitempty"`
	MCP     string `json:"mcp,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}

func (n *NativeConnections) recordServiceAccess(ctx context.Context, record executionRecord, statuses []command.ServiceAccessStatus) error {
	observed := make([]serviceAccessRecord, 0, len(statuses))
	for _, status := range statuses {
		observed = append(observed, serviceAccessRecord{Service: status.Service, Target: status.Target, Plugin: status.Plugin, MCP: status.MCP, Status: status.Status, Reason: status.Reason})
	}
	encoded, err := json.Marshal(observed)
	if err != nil {
		return oops.Wrap(err)
	}
	var prior []serviceAccessRecord
	if len(record.ServiceAccessJSON) > 0 {
		if err := json.Unmarshal(record.ServiceAccessJSON, &prior); err != nil {
			return oops.Wrap(err)
		}
	}
	previous, err := json.Marshal(prior)
	if err != nil {
		return oops.Wrap(err)
	}
	if bytes.Equal(encoded, previous) {
		return nil
	}
	return n.provisioning.technical(ctx, record, "service_access_json = ?", encoded)
}

// withdraw clears the delivered credentials of a run its Work asked to exit,
// and discards an unfinished preparation, while its process may still need
// the connection to report its exit. An environment that is gone holds no
// credentials to clear; only its authoritative absence, not a failed
// endpoint lookup, says so.
func (n *NativeConnections) withdraw(ctx context.Context, record executionRecord) error {
	authority, err := n.provisioning.authority(record)
	if err != nil {
		return err
	}
	return n.credentials.withLock(ctx, record.SandboxID, func() error {
		current, err := n.provisioning.current(ctx, record)
		if err != nil {
			return err
		}
		if delivery, delivers := authority.(credentialDelivery); delivers {
			if err := delivery.withdraw(ctx, current); err != nil {
				if _, state, _ := authority.resolve(ctx, current, n.http); state == environmentLost {
					return nil
				}
				return err
			}
		}
		if current.PreparationProcessID == "" || current.PreparationEnded {
			return nil
		}
		box, state, err := authority.resolve(ctx, current, n.http)
		if err != nil || state != environmentRunning {
			return err
		}
		return n.discardPluginPreparation(ctx, &current, box.client)
	})
}

// prepare sees the preparation process through to its exit, bounded by ctx,
// and reports each selected Plugin's installation and each planned
// repository's checkout. Re-attaching after an interrupted attempt replays
// the preparation from its start.
func (n *NativeConnections) prepare(ctx context.Context, record executionRecord, holding command.EnvironmentHolding) (domain.PreparationReport, error) {
	var none domain.PreparationReport
	box, err := n.resolve(ctx, record)
	if err != nil {
		return none, err
	}
	admitted, err := decodeStartRequest(record.RequestJSON)
	if err != nil {
		return none, oops.With("operation", "decode_native_request").Wrap(err)
	}
	if record.PreparationProcessID == "" {
		err := n.credentials.withLock(ctx, record.SandboxID, func() error {
			if err := holding(ctx); err != nil {
				return err
			}
			current, err := n.provisioning.current(ctx, record)
			if err == nil && current.PreparationProcessID == "" {
				err = n.startPreparation(ctx, &current, box.client, admitted)
			}
			record = current
			return err
		})
		if err != nil {
			return none, err
		}
	}
	return n.prepareEnvironment(ctx, &record, box.client, admitted)
}

// launch starts the Harness in the bound environment, with the run's
// Personal Variables handed over right before it where the authority
// delivers them, and returns its process and the platform variables they
// replaced. The execution records it before it is connected; an uncertain
// record leaves the process to the environment's deletion.
func (n *NativeConnections) launch(ctx context.Context, record executionRecord, variables []domain.PersonalVariable, holding command.EnvironmentHolding) (domain.HarnessLaunch, error) {
	authority, err := n.provisioning.authority(record)
	if err != nil {
		return domain.HarnessLaunch{}, err
	}
	box, err := n.resolve(ctx, record)
	if err != nil {
		return domain.HarnessLaunch{}, err
	}
	var launched domain.HarnessLaunch
	err = n.credentials.withLock(ctx, record.SandboxID, func() error {
		// An exit asked while preparation ran must not start the Harness
		// (Exit request ends delivery).
		if err := holding(ctx); err != nil {
			return err
		}
		current, err := n.provisioning.current(ctx, record)
		if err != nil {
			return err
		}
		if current.LaunchCommand == "" || current.NativeSessionID == "" {
			return domain.ErrExecutionRequest
		}
		var handover variableHandover
		delivery, delivers := authority.(variableDelivery)
		delivers = delivers && len(variables) > 0
		if delivers {
			if handover, err = delivery.deliverVariables(ctx, current, box.client, variables); err != nil {
				return err
			}
		}
		var reported []string
		launched.ProcessID, reported, err = createHarness(ctx, box.client, current.LaunchCommand, handover.carried)
		if err != nil && delivers {
			withdrawUnlaunchedVariables(ctx, delivery, current, box.client)
		}
		launched.ReplacedVariables = mergeNames(handover.replaced, reported)
		return err
	})
	return launched, err
}

// createHarness creates the Harness process, carrying the variables its
// creation carries, if any, and returns the names of the variables of its
// environment that the endpoint reports they replaced. A process reserved
// without them, by an endpoint that ignored them, is deleted before it could
// start without them, and the launch fails for its bounded retry, its
// setback naming the outdated Talgent Computer.
func createHarness(ctx context.Context, client *execd.Client, command string, carried map[string]string) (string, []string, error) {
	if carried == nil {
		id, err := client.Create(ctx, domain.WorkspacePath, command)
		return id, nil, err
	}
	created, err := client.CreateWithVariables(ctx, domain.WorkspacePath, command, carried)
	if errors.Is(err, execd.ErrVariablesIgnored) {
		ignored := errors.Join(oops.With("operation", "carry_personal_variables").Wrap(err), client.Delete(ctx, created.ID))
		return "", nil, domain.StartSetback(outdatedComputer, ignored)
	}
	return created.ID, created.Replaced, err
}

// outdatedComputer names, without a value, why a Managed Harness did not
// start with its Personal Variables.
const outdatedComputer = "the Computer's Talgent Computer predates Personal Variables and must be upgraded to receive them"

// mergeNames is the names of a and b, in name order, each once.
func mergeNames(a, b []string) []string {
	names := slices.Concat(a, b)
	slices.Sort(names)
	return slices.Compact(names)
}

// withdrawUnlaunchedVariables removes the Personal Variables a failed launch
// delivered, so they do not wait in the sandbox for a retry that may never
// come. It is best effort, bounded apart from the launch's own context: the
// launch's failure decides what follows, a retry delivers them anew in their
// place and the sandbox's deletion ends any file left behind.
func withdrawUnlaunchedVariables(ctx context.Context, delivery variableDelivery, record executionRecord, client *execd.Client) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), variableWithdrawalTimeout)
	defer cancel()
	if err := delivery.withdrawVariables(ctx, record, client); err != nil {
		slog.Default().WarnContext(ctx, "personal variables of a failed launch not withdrawn",
			slog.String("work_id", record.SessionID), slog.String("execution_id", record.ID), logging.Error(err))
	}
}

// variableWithdrawalTimeout bounds withdrawing a failed launch's Personal
// Variables.
const variableWithdrawalTimeout = 10 * time.Second

// connect hands the launched process to Dispatcher. It resolves the
// environment and gives the process the run's Personal Variables again where
// the environment lost them before the process ever ran: no preparation,
// other delivery or cleanup.
func (n *NativeConnections) connect(ctx context.Context, record executionRecord, variables []domain.PersonalVariable) error {
	authority, err := n.provisioning.authority(record)
	if err != nil {
		return err
	}
	box, err := n.resolve(ctx, record)
	if err != nil {
		return err
	}
	if delivery, delivers := authority.(variableDelivery); delivers && len(variables) > 0 {
		if err := delivery.restoreVariables(ctx, record, box.client, variables); err != nil {
			return err
		}
	}
	request := &dispatcherprivatev1.ConnectRequest{
		WorkId:   record.SessionID,
		Endpoint: box.endpoint, AccessToken: box.token, ProcessId: record.ProcessID, NativeSessionId: record.NativeSessionID,
	}
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Authorization", "Bearer "+n.token)
	if _, err := n.dispatcher.Connect(ctx, request); err != nil {
		if ctx.Err() != nil {
			return oops.Wrap(ctx.Err())
		}
		return oops.With("operation", "connect_native_execution").Wrap(err)
	}
	return nil
}
