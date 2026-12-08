// Package taskhandler runs Account's tasks, each by one Application use case.
package taskhandler

import (
	"context"

	componenttask "github.com/go-jimu/components/task"

	accounttaskv1 "github.com/talgent-work/workbench/gen/account/task/v1"
	applicationtask "github.com/talgent-work/workbench/internal/business/account/application/task"
)

// SigningKeyRotation is the use case RotateSigningKeysHandler delegates to.
type SigningKeyRotation interface {
	RotateSigningKeys(ctx context.Context) error
}

// RotateSigningKeysHandler rotates the signing keys; a failed run is
// replaced by the next.
type RotateSigningKeysHandler struct{ app SigningKeyRotation }

func NewRotateSigningKeysHandler(app SigningKeyRotation) *RotateSigningKeysHandler {
	return &RotateSigningKeysHandler{app: app}
}

func (h *RotateSigningKeysHandler) Handle(ctx context.Context, _ componenttask.Task, _ *accounttaskv1.RotateSigningKeysTaskV1) error {
	return h.app.RotateSigningKeys(ctx)
}

// RefreshSecretForgetting is the use case ForgetReplacedRefreshSecretsHandler
// delegates to.
type RefreshSecretForgetting interface {
	ForgetReplacedRefreshSecrets(ctx context.Context) error
}

// ForgetReplacedRefreshSecretsHandler forgets replaced refresh secrets; a
// failed run is replaced by the next.
type ForgetReplacedRefreshSecretsHandler struct{ app RefreshSecretForgetting }

func NewForgetReplacedRefreshSecretsHandler(app RefreshSecretForgetting) *ForgetReplacedRefreshSecretsHandler {
	return &ForgetReplacedRefreshSecretsHandler{app: app}
}

func (h *ForgetReplacedRefreshSecretsHandler) Handle(ctx context.Context, _ componenttask.Task, _ *accounttaskv1.ForgetReplacedRefreshSecretsTaskV1) error {
	return h.app.ForgetReplacedRefreshSecrets(ctx)
}

// Maintenance is every use case Account's tasks delegate to.
type Maintenance interface {
	SigningKeyRotation
	RefreshSecretForgetting
}

// Bind binds a handler for each of Account's tasks to the maintenance lane.
func Bind(schemas *componenttask.SchemaRegistry, maintenance componenttask.Registrar, app Maintenance) error {
	if err := componenttask.Bind(schemas, maintenance, applicationtask.RotateSigningKeys, NewRotateSigningKeysHandler(app).Handle); err != nil {
		return err
	}
	return componenttask.Bind(schemas, maintenance, applicationtask.ForgetReplacedRefreshSecrets, NewForgetReplacedRefreshSecretsHandler(app).Handle)
}
