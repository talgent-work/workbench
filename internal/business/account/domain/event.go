package domain

import (
	domainevent "github.com/go-jimu/components/event"

	"github.com/talgent-work/workbench/internal/pkg/occurrence"
)

type EventKind = domainevent.Kind
type Event = domainevent.Event
type EventCollection = domainevent.Collection

// Occurrence names an event: its EventID, a UUIDv7 given when the Aggregate
// records it, and its OccurredAt. A publication reads both from the event.
type Occurrence = occurrence.Occurrence

func NewEventCollection() EventCollection { return domainevent.NewCollection() }

const EventKindApplicationRemoved EventKind = "account.application.removed"

// ApplicationRemovedEvent records that its Application Owner removed an
// Application for good (ApplicationRemoved); Account publishes it as the
// Application Removed Published Fact.
type ApplicationRemovedEvent struct {
	Occurrence
	ApplicationID ApplicationID `json:"application_id"`
}

func (ApplicationRemovedEvent) Kind() EventKind { return EventKindApplicationRemoved }
func (e ApplicationRemovedEvent) Key() string   { return string(e.ApplicationID) }
