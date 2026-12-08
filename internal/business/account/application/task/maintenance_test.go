package task_test

import (
	"testing"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	accounttaskv1 "github.com/talgent-work/workbench/gen/account/task/v1"
	applicationtask "github.com/talgent-work/workbench/internal/business/account/application/task"
)

// Account's maintenance tasks keep the kinds queued before, on the
// maintenance lane, with their generated payloads and no fixed ID.
func TestMaintenanceTasksCarryTheirKindAndPayload(t *testing.T) {
	for name, tc := range map[string]struct {
		build   func() (componenttask.Task, error)
		kind    componenttask.Kind
		payload proto.Message
	}{
		"rotate": {applicationtask.NewRotateSigningKeys, "account.signing-keys.rotate.v1", &accounttaskv1.RotateSigningKeysTaskV1{}},
		"forget": {applicationtask.NewForgetReplacedRefreshSecrets, "account.refresh-secrets.forget.v1", &accounttaskv1.ForgetReplacedRefreshSecretsTaskV1{}},
	} {
		t.Run(name, func(t *testing.T) {
			task, err := tc.build()
			require.NoError(t, err)
			require.Equal(t, tc.kind, task.Kind())
			require.Equal(t, applicationtask.MaintenanceQueue, task.Queue())
			require.Empty(t, task.ID())
			require.NoError(t, componenttask.DecodeProto(task, tc.payload))
		})
	}
}
