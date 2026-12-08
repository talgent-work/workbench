package occurrence

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Each recorded event gets its own UUIDv7, in recording order, and the time
// it occurred in UTC.
func TestEachOccurrenceNamesItsEventAndWhenItOccurred(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	first, second := At(at), At(at)

	require.Equal(t, at.UTC(), first.OccurredAt)
	require.Equal(t, time.UTC, first.OccurredAt.Location())
	require.NotEqual(t, first.EventID, second.EventID)
	id, err := uuid.Parse(first.EventID)
	require.NoError(t, err)
	require.Equal(t, uuid.Version(7), id.Version())
	require.Less(t, first.EventID, second.EventID, "UUIDv7 orders by recording")
}

// A fact a retry may record again is named by what identifies it: every
// recording of it carries one EventID, and another fact another.
func TestAFactIsNamedTheSameOnEveryRecording(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	first := Of(at, "agent.input-settled", "work-1", "input-1", "dropped")
	again := Of(at.Add(time.Minute), "agent.input-settled", "work-1", "input-1", "dropped")

	require.Equal(t, first.EventID, again.EventID)
	require.Equal(t, at.UTC(), first.OccurredAt)
	id, err := uuid.Parse(first.EventID)
	require.NoError(t, err)
	require.Equal(t, uuid.Version(5), id.Version())
	for _, other := range []Occurrence{
		Of(at, "agent.input-settled", "work-1", "input-1", "completed"),
		Of(at, "agent.input-settled", "work-1", "input-2", "dropped"),
		Of(at, "agent.input-settled", "work-1input-1", "dropped"),
		Of(at, "other.kind", "work-1", "input-1", "dropped"),
	} {
		require.NotEqual(t, first.EventID, other.EventID)
	}
}
