package domain_test

import (
	"encoding/json"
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

// A settlement recorded again, such as by the retry of a buffer drop that
// failed, is the same Domain Event, so its caller receives it once; another
// input's or another outcome's is another.
func TestASettlementRecordedAgainIsTheSameEvent(t *testing.T) {
	at := time.Now()
	first, err := domain.SettleInput("work-1", "input-1", domain.InputDropped, at)
	require.NoError(t, err)
	again, err := domain.SettleInput("work-1", "input-1", domain.InputDropped, at.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, first.EventID, again.EventID)

	s := newSession(t)
	s.Events = domain.NewEventCollection()
	require.NoError(t, s.RecordInputSettled("input-1", domain.InputCompleted, at))
	recorded := s.Events.Drain()[0].(domain.InputSettled)
	completed, err := domain.SettleInput(s.ID, "input-1", domain.InputCompleted, at)
	require.NoError(t, err)
	require.Equal(t, completed.EventID, recorded.EventID, "a Work's settlement is named alike")
	for _, other := range []domain.InputOutcome{domain.InputDropped, domain.InputAbandoned} {
		settled, err := domain.SettleInput(s.ID, "input-1", other, at)
		require.NoError(t, err)
		require.NotEqual(t, completed.EventID, settled.EventID)
	}
}

// An execution's events keep their nested facts in the Outbox under stable
// snake_case names, as their own fields are, so a record outlives a rename
// of a Go field.
func TestNestedEventFactsAreStoredUnderStableNames(t *testing.T) {
	encoded, err := json.Marshal(domain.ExecutionExited{Exit: domain.HarnessExit{ExitCode: 2, Reason: "killed"}})
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"exit":{"exit_code":2,"reason":"killed"}`)

	encoded, err = json.Marshal(domain.ExecutionCheckoutsEnded{Checkouts: []domain.RepositoryCheckout{{RepositoryID: "repo", CheckedOut: true}, {RepositoryID: "other", Reason: "not found"}}})
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"checkouts":[{"repository_id":"repo","checked_out":true},{"repository_id":"other","checked_out":false,"reason":"not found"}]`)
}

// An Input Settled an Outbox record of the earlier release stores, where
// event_id and occurred_at came from an embedded value, decodes with the same
// EventID and OccurredAt and encodes back under the same names; the same
// settlement recorded now is named as that release named it, so a consumer's
// Inbox drops it across the release.
func TestAStoredInputSettledKeepsItsEventIDAndTime(t *testing.T) {
	stored := `{"event_id":"b2449f37-b496-5dab-8a30-f76be2da656f","occurred_at":"2026-12-08T01:00:00Z","work_id":"work-1","input_id":"input-1","outcome":"dropped"}`

	var settled domain.InputSettled
	require.NoError(t, json.Unmarshal([]byte(stored), &settled))
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	require.Equal(t, domain.InputSettled{
		EventID: "b2449f37-b496-5dab-8a30-f76be2da656f", OccurredAt: at, WorkID: "work-1", InputID: "input-1", Outcome: domain.InputDropped,
	}, settled)
	encoded, err := json.Marshal(settled)
	require.NoError(t, err)
	require.JSONEq(t, stored, string(encoded))

	again, err := domain.SettleInput("work-1", "input-1", domain.InputDropped, at)
	require.NoError(t, err)
	require.Equal(t, settled, again)
}
