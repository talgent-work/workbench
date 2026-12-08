// Package occurrence names one recorded Domain Event: its EventID, a UUIDv7
// given when the Aggregate records the event, and its OccurredAt. Every
// context's events embed Occurrence, so a must-run handler and a publication
// read both from the event, never from the clock, and every retry of the
// event builds the same result: a published payload's event_id is the
// event's EventID and its times are the event's.
//
// It holds a value only, so domain code imports it.
package occurrence

import (
	"time"

	"github.com/google/uuid"
)

// Occurrence is embedded in every Domain Event. Its JSON names are those of
// the event's stored form, which an Outbox record keeps across releases.
type Occurrence struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
}

// At names an event the Aggregate records now, that occurred at at: a new
// UUIDv7 and at in UTC.
func At(at time.Time) Occurrence {
	return Occurrence{EventID: uuid.Must(uuid.NewV7()).String(), OccurredAt: at.UTC()}
}

// Now names an event the Aggregate records now, that occurred now.
func Now() Occurrence { return At(time.Now()) }

// Named returns the Occurrence, so code holding an event of any type reads
// the Occurrence it embeds.
func (o Occurrence) Named() Occurrence { return o }
