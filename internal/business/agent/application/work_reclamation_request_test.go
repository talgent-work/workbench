package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/application"
	"github.com/talgent-work/workbench/internal/business/agent/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// A Cloud Work that reached Closed has its reclamation requested as a task
// keyed by the Work, so the same event handled again collapses into the task
// already queued; a Work on a Managed Computer mounted no Work Directories
// and requests none.
func TestAClosedCloudWorkRequestsItsReclamationOncePerWork(t *testing.T) {
	f := newRecoveryFixture(&application.Application{}, executionLookups{}, nil)
	reclamations := eventhandler.NewWorkReclamations(f.recovery)
	closed := domain.WorkClosedEvent{WorkID: "work", Cloud: true}

	require.NoError(t, reclamations.Handle(context.Background(), closed))
	require.NoError(t, reclamations.Handle(context.Background(), closed))
	require.NoError(t, reclamations.Handle(context.Background(), domain.WorkClosedEvent{WorkID: "managed"}))

	require.Equal(t, []string{"agent:workspace-reclamation:work", "agent:workspace-reclamation:work"}, f.enqueuer.keys, "both requests carry the Work's key")
}
