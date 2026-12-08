// Package eventtest checks the Occurrence of recorded Domain Events, so a
// test compares the rest of an event with a literal.
package eventtest

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/pkg/occurrence"
)

// Named fails unless every event carries an Occurrence naming it: a UUIDv7
// EventID, or the UUIDv5 of a fact (occurrence.Of), distinct across events, and a non-zero OccurredAt in UTC. It
// returns the events with their Occurrence zeroed, to compare with literals.
func Named[E any](t testing.TB, events []E) []E {
	t.Helper()
	seen := make(map[string]bool, len(events))
	for _, event := range events {
		value := reflect.ValueOf(&event).Elem()
		if value.Kind() == reflect.Interface {
			value = value.Elem()
		}
		field := value.FieldByName("Occurrence")
		require.True(t, field.IsValid(), "%T embeds occurrence.Occurrence", event)
		named, ok := field.Interface().(occurrence.Occurrence)
		require.True(t, ok, "%T embeds occurrence.Occurrence", event)
		id, err := uuid.Parse(named.EventID)
		require.NoError(t, err, "%T carries an EventID", event)
		require.Contains(t, []uuid.Version{5, 7}, id.Version(), "%T carries a UUIDv7 or a fact's UUIDv5 EventID", event)
		require.False(t, seen[named.EventID], "%T carries its own EventID", event)
		seen[named.EventID] = true
		require.False(t, named.OccurredAt.IsZero(), "%T carries its OccurredAt", event)
		require.Equal(t, "UTC", named.OccurredAt.Location().String(), "%T occurred in UTC", event)
	}
	return Stripped(events)
}

// Stripped returns events with the Occurrence of each zeroed, to compare
// with literals in a test that does not check it; an event embedding none
// stays as it is.
func Stripped[E any](events []E) []E {
	if events == nil {
		return nil
	}
	stripped := make([]E, len(events))
	for i, event := range events {
		stripped[i] = event
		value := reflect.ValueOf(&event).Elem()
		if value.Kind() == reflect.Interface {
			value = value.Elem()
		}
		if value.Kind() != reflect.Struct || !value.FieldByName("Occurrence").IsValid() {
			continue
		}
		copied := reflect.New(value.Type()).Elem()
		copied.Set(value)
		copied.FieldByName("Occurrence").Set(reflect.Zero(copied.FieldByName("Occurrence").Type()))
		stripped[i] = copied.Interface().(E)
	}
	return stripped
}

// One is Named for a single event.
func One[E any](t testing.TB, event E) E {
	t.Helper()
	return Named(t, []E{event})[0]
}
