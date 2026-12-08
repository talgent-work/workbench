package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/testsupport/eventtest"
)

// Every event a Work and its execution record names itself when recorded,
// with an EventID of its own and the time it occurred, so its handlers and
// its publication build the same result on every retry.
func TestEveryRecordedEventIsNamed(t *testing.T) {
	s := newSession(t)
	ready(t, s)
	require.NoError(t, s.Stop("stop", false))
	exited(t, s, domain.HarnessExit{})
	released(t, s)
	require.NoError(t, s.Close("archive", domain.ClosureFacts{}))
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	require.NoError(t, s.RecordInputSettled("input-1", domain.InputCompleted, at))

	events := s.Events.Drain()
	require.NotEmpty(t, events)
	eventtest.Named(t, events)
	settled := events[len(events)-1].(domain.InputSettled)
	require.Equal(t, at, settled.OccurredAt, "a settlement occurred when it was reported")
}

// A settlement names its Work, its input and an outcome Agent knows; any
// other is refused before it is recorded.
func TestASettlementNamesItsInputAndAKnownOutcome(t *testing.T) {
	s := newSession(t)
	s.Events = domain.NewEventCollection()
	require.ErrorIs(t, s.RecordInputSettled(" ", domain.InputCompleted, time.Now()), domain.ErrInvalidInputSettlement)
	require.ErrorIs(t, s.RecordInputSettled("input-1", "lost", time.Now()), domain.ErrInvalidInputSettlement)
	require.Zero(t, s.Events.Len())
	settled, err := domain.SettleInput(s.ID, "input-1", domain.InputDropped, time.Now())
	require.NoError(t, err)
	require.Equal(t, domain.InputSettled{WorkID: s.ID, InputID: "input-1", Outcome: domain.InputDropped}, eventtest.One(t, settled))
}
