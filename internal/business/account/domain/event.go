package domain

import (
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/google/uuid"
)

type EventKind = domainevent.Kind
type Event = domainevent.Event
type EventCollection = domainevent.Collection

// newEventID gives an event the Aggregate records its EventID: a UUIDv7.
// An event carries its EventID and OccurredAt under the JSON names its
// Outbox record keeps; its handlers and its publication read both from it,
// never from the clock, so every retry builds the same result.
func newEventID() string { return uuid.Must(uuid.NewV7()).String() }

func NewEventCollection() EventCollection { return domainevent.NewCollection() }

const EventKindApplicationRemoved EventKind = "account.application.removed"

// ApplicationRemovedEvent records that its Application Owner removed an
// Application for good (ApplicationRemoved); Account publishes it as the
// Application Removed Published Fact.
type ApplicationRemovedEvent struct {
	EventID       string        `json:"event_id"`
	OccurredAt    time.Time     `json:"occurred_at"`
	ApplicationID ApplicationID `json:"application_id"`
}

func (ApplicationRemovedEvent) Kind() EventKind { return EventKindApplicationRemoved }
func (e ApplicationRemovedEvent) Key() string   { return string(e.ApplicationID) }
