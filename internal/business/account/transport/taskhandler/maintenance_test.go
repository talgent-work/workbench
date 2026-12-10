package taskhandler_test

import (
	"context"
	"errors"
	"testing"

	componenttask "github.com/go-jimu/components/task"
	"github.com/stretchr/testify/require"

	applicationtask "github.com/talgent-work/workbench/internal/business/account/application/task"
	"github.com/talgent-work/workbench/internal/business/account/transport/taskhandler"
)

type maintenance struct {
	calls []string
	err   error
}

func (m *maintenance) RotateSigningKeys(context.Context) error {
	m.calls = append(m.calls, "rotate")
	return m.err
}

func (m *maintenance) ForgetReplacedRefreshSecrets(context.Context) error {
	m.calls = append(m.calls, "forget")
	return m.err
}

// kinds records what is bound to a lane.
type kinds struct {
	*componenttask.Router
	bound []componenttask.Kind
}

func (k *kinds) Register(handler componenttask.Handler) error {
	k.bound = append(k.bound, handler.Kind())
	return k.Router.Register(handler)
}

// Every task Account schedules is bound, and each runs its one use case once,
// returning its failure for the next run to replace.
func TestEachMaintenanceTaskRunsItsUseCaseOnce(t *testing.T) {
	app := &maintenance{}
	lane := &kinds{Router: componenttask.NewRouter()}
	require.NoError(t, taskhandler.Bind(componenttask.NewSchemaRegistry(), lane, app))
	require.ElementsMatch(t, []componenttask.Kind{applicationtask.RotateSigningKeys.Kind, applicationtask.ForgetReplacedRefreshSecrets.Kind}, lane.bound)

	rotate, err := applicationtask.NewRotateSigningKeys()
	require.NoError(t, err)
	forget, err := applicationtask.NewForgetReplacedRefreshSecrets()
	require.NoError(t, err)
	require.NoError(t, lane.Handle(context.Background(), rotate))
	require.NoError(t, lane.Handle(context.Background(), forget))
	require.Equal(t, []string{"rotate", "forget"}, app.calls)

	app.err = errors.New("keys unavailable")
	err = lane.Handle(context.Background(), rotate)
	require.ErrorIs(t, err, app.err)
	require.NotErrorIs(t, err, componenttask.ErrPermanent, "a failed run is an ordinary failure")
}
