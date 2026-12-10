// Package eventtest checks the EventID and OccurredAt each recorded Domain
// Event declares, so a test compares the rest of an event with a literal.
package eventtest

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Named fails unless every event names itself: an EventID that is a UUIDv7
// or the UUIDv5 of a fact, distinct across events, and a non-zero OccurredAt
// in UTC. It returns the events with both zeroed, to compare with literals.
func Named[E any](t testing.TB, events []E) []E {
	t.Helper()
	seen := make(map[string]bool, len(events))
	for _, event := range events {
		value := eventValue(event)
		eventID, ok := field[string](value, "EventID")
		require.True(t, ok, "%T declares an EventID string", event)
		occurredAt, ok := field[time.Time](value, "OccurredAt")
		require.True(t, ok, "%T declares an OccurredAt time", event)
		id, err := uuid.Parse(eventID)
		require.NoError(t, err, "%T carries an EventID", event)
		require.Contains(t, []uuid.Version{5, 7}, id.Version(), "%T carries a UUIDv7 or a fact's UUIDv5 EventID", event)
		require.False(t, seen[eventID], "%T carries its own EventID", event)
		seen[eventID] = true
		require.False(t, occurredAt.IsZero(), "%T carries its OccurredAt", event)
		require.Equal(t, "UTC", occurredAt.Location().String(), "%T occurred in UTC", event)
	}
	return Stripped(events)
}

// Stripped returns events with the EventID and OccurredAt of each zeroed,
// to compare with literals in a test that does not check them; an event
// declaring neither stays as it is.
func Stripped[E any](events []E) []E {
	if events == nil {
		return nil
	}
	stripped := make([]E, len(events))
	for i, event := range events {
		stripped[i] = event
		value := eventValue(event)
		if value.Kind() != reflect.Struct {
			continue
		}
		copied := reflect.New(value.Type()).Elem()
		copied.Set(value)
		for _, name := range []string{"EventID", "OccurredAt"} {
			if f := copied.FieldByName(name); f.IsValid() {
				f.Set(reflect.Zero(f.Type()))
			}
		}
		stripped[i] = copied.Interface().(E)
	}
	return stripped
}

// One is Named for a single event.
func One[E any](t testing.TB, event E) E {
	t.Helper()
	return Named(t, []E{event})[0]
}

func eventValue[E any](event E) reflect.Value {
	value := reflect.ValueOf(&event).Elem()
	if value.Kind() == reflect.Interface {
		value = value.Elem()
	}
	return value
}

func field[T any](value reflect.Value, name string) (T, bool) {
	var zero T
	if value.Kind() != reflect.Struct {
		return zero, false
	}
	f := value.FieldByName(name)
	if !f.IsValid() {
		return zero, false
	}
	v, ok := f.Interface().(T)
	return v, ok
}
