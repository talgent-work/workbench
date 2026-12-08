// Package taskprocessor runs Account's periodic tasks.
package taskprocessor

import (
	"context"

	componenttask "github.com/go-jimu/components/task"

	applicationtask "github.com/talgent-work/workbench/internal/business/account/application/task"
)

// Maintenance is the use cases the periodic tasks delegate to.
type Maintenance interface {
	RotateSigningKeys(ctx context.Context) error
	ForgetReplacedRefreshSecrets(ctx context.Context) error
}

// processor runs one periodic task; a failed run is replaced by the next.
type processor struct {
	kind componenttask.Kind
	run  func(context.Context) error
}

var _ componenttask.Handler = processor{}

func (p processor) Kind() componenttask.Kind { return p.kind }

func (p processor) Handle(ctx context.Context, _ componenttask.Task) error { return p.run(ctx) }

// NewMaintenanceProcessors are the processors of Account's periodic tasks.
func NewMaintenanceProcessors(app Maintenance) []componenttask.Handler {
	return []componenttask.Handler{
		processor{kind: applicationtask.RotateSigningKeysType, run: app.RotateSigningKeys},
		processor{kind: applicationtask.ForgetReplacedRefreshSecretsType, run: app.ForgetReplacedRefreshSecrets},
	}
}
