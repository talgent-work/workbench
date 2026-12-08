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
