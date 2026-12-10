// Package task defines Account's task contracts: each task's kind, lane and
// construction.
package task

import (
	componenttask "github.com/go-jimu/components/task"

	accounttaskv1 "github.com/talgent-work/workbench/gen/account/task/v1"
)

// MaintenanceQueue is the lane Account rotates signing keys and forgets
// replaced refresh secrets on.
const MaintenanceQueue = "account-maintenance"

var (
	// RotateSigningKeys rotates Account's signing keys.
	RotateSigningKeys = componenttask.Definition{Kind: "account.signing-keys.rotate.v1", Queue: MaintenanceQueue}
	// ForgetReplacedRefreshSecrets forgets the refresh secrets replaced long
	// enough ago.
	ForgetReplacedRefreshSecrets = componenttask.Definition{Kind: "account.refresh-secrets.forget.v1", Queue: MaintenanceQueue}
)

// NewRotateSigningKeys builds the rotation of the signing keys.
func NewRotateSigningKeys() (componenttask.Task, error) {
	return componenttask.NewProto(RotateSigningKeys, &accounttaskv1.RotateSigningKeysTaskV1{})
}

// NewForgetReplacedRefreshSecrets builds the forgetting of replaced refresh
// secrets.
func NewForgetReplacedRefreshSecrets() (componenttask.Task, error) {
	return componenttask.NewProto(ForgetReplacedRefreshSecrets, &accounttaskv1.ForgetReplacedRefreshSecretsTaskV1{})
}
