// Package occurrence names one recorded Domain Event: its EventID, a UUIDv7
// given when the Aggregate records the event, or, for a fact a retry may
// record again, a UUIDv5 of the fact (Of), and its OccurredAt. Every
// context's events embed Occurrence, so a must-run handler and a publication
// read both from the event, never from the clock, and every retry of the
// event builds the same result: a published payload's event_id is the
// event's EventID and its times are the event's.
//
// It holds a value only, so domain code imports it.
package occurrence

import (
	"strings"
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

// factNamespace is the UUIDv5 namespace of the facts Of names. It never
// changes: a fact recorded before and after a release keeps its EventID.
var factNamespace = uuid.MustParse("5f0c2a8e-4d6b-4e1f-9a43-7c2d8b1e6f90")

// Of names an event recording a fact that a retry, a recovery or a sweep
// may record again, such as an input's settlement: its EventID is a UUIDv5
// of kind and the parts that identify the fact, the same on every
// recording, so the fact's every dispatch publishes one message, which a
// consumer's Inbox applies once. at in UTC is when this recording saw it.
func Of(at time.Time, kind string, parts ...string) Occurrence {
	name := strings.Join(append([]string{kind}, parts...), "\x00")
	return Occurrence{EventID: uuid.NewSHA1(factNamespace, []byte(name)).String(), OccurredAt: at.UTC()}
}

// Now names an event the Aggregate records now, that occurred now.
func Now() Occurrence { return At(time.Now()) }

// Named returns the Occurrence, so code holding an event of any type reads
// the Occurrence it embeds.
func (o Occurrence) Named() Occurrence { return o }
