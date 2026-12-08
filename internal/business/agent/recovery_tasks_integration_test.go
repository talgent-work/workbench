//go:build integration

package agent_test

import (
	"testing"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/transport/taskhandler"
)

// recoveryTask is the handler the recovery lane runs kind with, as the
// module binds it.
func recoveryTask(t *testing.T, recovery taskhandler.Recovery, kind componenttask.Kind) componenttask.Handler {
	t.Helper()
	router := componenttask.NewRouter()
	require.NoError(t, taskhandler.BindRecovery(componenttask.NewSchemaRegistry(), router, recovery))
	return componenttask.NewRawHandler(kind, router.Handle)
}
