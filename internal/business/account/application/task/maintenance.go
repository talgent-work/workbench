// Package task holds Account's periodic tasks.
package task

import (
	"time"

	componenttask "github.com/go-jimu/components/task"
	"google.golang.org/protobuf/proto"

	accounttaskv1 "github.com/talgent-work/workbench/gen/account/task/v1"
)

// MaintenanceQueue is the lane Account rotates signing keys and forgets
// replaced refresh secrets on.
const MaintenanceQueue = "account-maintenance"

const (
	RotateSigningKeysType            componenttask.Kind = "account.signing-keys.rotate.v1"
	ForgetReplacedRefreshSecretsType componenttask.Kind = "account.refresh-secrets.forget.v1"
)

// NewRotateSigningKeys is the periodic task rotating signing keys every hour
// on the hour, UTC (Keys outlive their tokens). Every replica's scheduler
// fires it; uniqueness keeps one run per hour, and a failed run is replaced
// by the next.
func NewRotateSigningKeys() (componenttask.Periodic, error) {
	return periodic(RotateSigningKeysType, "0 * * * *", time.Hour, &accounttaskv1.RotateSigningKeysTaskV1{})
}

// NewForgetReplacedRefreshSecrets is the periodic task forgetting replaced
// refresh secrets every 24 hours at midnight, UTC.
func NewForgetReplacedRefreshSecrets() (componenttask.Periodic, error) {
	return periodic(ForgetReplacedRefreshSecretsType, "0 0 * * *", 24*time.Hour, &accounttaskv1.ForgetReplacedRefreshSecretsTaskV1{})
}

func periodic(kind componenttask.Kind, cron string, interval time.Duration, message proto.Message) (componenttask.Periodic, error) {
	schedule, err := componenttask.CronSchedule(cron, componenttask.WithLocation("UTC"))
	if err != nil {
		return componenttask.Periodic{}, err
	}
	payload, err := proto.Marshal(message)
	if err != nil {
		return componenttask.Periodic{}, err
	}
	queued, err := componenttask.New(componenttask.Definition{Kind: kind, Queue: MaintenanceQueue}, payload)
	if err != nil {
		return componenttask.Periodic{}, err
	}
	// A run is bounded well within its interval, so a stuck one never
	// overlaps the next.
	return componenttask.NewPeriodic(string(kind), schedule, queued,
		componenttask.WithMaxRetry(0), componenttask.WithTimeout(10*time.Minute), componenttask.WithUnique(interval*9/10))
}
