package taskhandler

import (
	"context"

	componenttask "github.com/go-jimu/components/task"
)

// Task kinds Agent no longer enqueues. A task of such a kind may still wait in
// a queue from before the deployment that removed it; with no handler the
// worker would retry it without end. It is dropped instead: the periodic sweep
// wakes whatever it was recovering under the current tasks within one interval.
// An entry may go once every deployment has run a version that drops it.
var (
	retiredRecoveryKinds = []componenttask.Kind{
		"agent.allocation.reconcile.v1",
		"agent.allocation.reconnect.v1",
		"agent.allocation.observe-sandbox.v1",
		"agent.allocation.deliver-credentials.v1",
		"agent.allocation.sync-inputs.v1",
		"agent.work-creation.recover.v1",
		"agent.continuation.recover.v1",
	}
	retiredPreparationKinds = []componenttask.Kind{
		"agent.allocation.prepare.v1",
		"agent.initial-execution.prepare.v1",
	}
)

// retire drops each queued task of a removed kind; the lane logs it as
// completed.
func retire(lane componenttask.Registrar, kinds []componenttask.Kind) error {
	for _, kind := range kinds {
		if err := lane.Register(componenttask.NewRawHandler(kind, func(context.Context, componenttask.Task) error { return nil })); err != nil {
			return err
		}
	}
	return nil
}
