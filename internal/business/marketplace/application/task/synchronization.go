package task

import (
	componenttask "github.com/go-jimu/components/task"
	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
	"google.golang.org/protobuf/proto"
)

const SynchronizationType componenttask.Kind = "marketplace.synchronize.v1"

// The repository's component v0.10.2 exposes raw envelopes; protobuf remains
// the durable payload contract until its native protobuf helpers are adopted.
func NewSynchronization(runID string) (componenttask.Task, error) {
	payload, err := proto.Marshal(&marketplacetaskv1.SynchronizeCatalogTaskV1{RunId: runID})
	if err != nil {
		return componenttask.Task{}, err
	}
	return componenttask.New(componenttask.Definition{Kind: SynchronizationType, Queue: "marketplace-maintenance"}, payload)
}
