// Package task defines Marketplace's task contracts: each task's kind, lane
// and construction.
package task

import (
	componenttask "github.com/go-jimu/components/task"

	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
)

// CatalogQueue is the lane Marketplace synchronizes its catalog on.
const CatalogQueue = "marketplace-maintenance"

// SynchronizeCatalog synchronizes the Plugin catalog with its source.
var SynchronizeCatalog = componenttask.Definition{Kind: "marketplace.synchronize.v1", Queue: CatalogQueue}

// NewSynchronizeCatalog builds a synchronization: the reserved run runID, or
// with no runID a periodic one.
func NewSynchronizeCatalog(runID string) (componenttask.Task, error) {
	return componenttask.NewProto(SynchronizeCatalog, &marketplacetaskv1.SynchronizeCatalogTaskV1{RunId: runID})
}
