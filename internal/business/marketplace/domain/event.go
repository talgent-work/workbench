package domain

import "github.com/google/uuid"

// newEventID gives an event the Aggregate records its EventID: a UUIDv7.
// An event carries its EventID and OccurredAt under the JSON names its
// Outbox record keeps; its handlers and its publication read both from it,
// never from the clock, so every retry builds the same result.
func newEventID() string { return uuid.Must(uuid.NewV7()).String() }
