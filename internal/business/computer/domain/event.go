package domain

import (
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/google/uuid"
)

type EventKind = domainevent.Kind
type Event = domainevent.Event
type EventCollection = domainevent.Collection

func NewEventCollection() EventCollection { return domainevent.NewCollection() }

// newEventID gives an event the Aggregate records its EventID: a UUIDv7.
// An event carries its EventID and OccurredAt under the JSON names its
// Outbox record keeps; its handlers and its publication read both from it,
// never from the clock, so every retry builds the same result.
func newEventID() string { return uuid.Must(uuid.NewV7()).String() }

const (
	EventKindDeskAssigned EventKind = "computer.desk.assigned"
	EventKindDeskOccupied EventKind = "computer.desk.occupied"
	EventKindDeskSeated   EventKind = "computer.desk.seated"
	EventKindDeskVacated  EventKind = "computer.desk.vacated"

	EventKindComputerBecameUnreachable EventKind = "computer.became_unreachable"
	EventKindComputerBecameReachable   EventKind = "computer.became_reachable"
	EventKindComputerRemoved           EventKind = "computer.removed"
)

// ComputerRemoved records that its owner removed a Managed Computer: its
// credential is revoked for good, every Desk on it leaves, and the
// execution environment of every Work on it is lost. It occurred when it
// was removed.
type ComputerRemoved struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	ComputerID string    `json:"computer_id"`
}

func (ComputerRemoved) Kind() EventKind { return EventKindComputerRemoved }
func (e ComputerRemoved) Key() string   { return e.ComputerID }

// ComputerBecameUnreachable records that the platform lost reach of a
// Managed Computer: since when, and when that loss was recorded.
type ComputerBecameUnreachable struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	ComputerID string    `json:"computer_id"`
	Since      time.Time `json:"since"`
}

func (ComputerBecameUnreachable) Kind() EventKind { return EventKindComputerBecameUnreachable }
func (e ComputerBecameUnreachable) Key() string   { return e.ComputerID }

// ComputerBecameReachable records that the platform reaches a Managed
// Computer again.
type ComputerBecameReachable struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	ComputerID string    `json:"computer_id"`
}

func (ComputerBecameReachable) Kind() EventKind { return EventKindComputerBecameReachable }
func (e ComputerBecameReachable) Key() string   { return e.ComputerID }

// DeskAssigned records that a Computer assigned room to the head of its
// Waiting Line; that Desk seats the run it was waiting for.
type DeskAssigned struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	ComputerID string    `json:"computer_id"`
	DeskID     string    `json:"desk_id"`
}

func (DeskAssigned) Kind() EventKind { return EventKindDeskAssigned }
func (e DeskAssigned) Key() string   { return e.DeskID }

// DeskOccupied records that a Desk opened holding room, so its run may
// proceed at once.
type DeskOccupied struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	DeskID     string    `json:"desk_id"`
	WorkID     string    `json:"work_id"`
}

func (DeskOccupied) Kind() EventKind { return EventKindDeskOccupied }
func (e DeskOccupied) Key() string   { return e.DeskID }

// DeskSeated records that a waiting Desk took the room its Computer assigned
// to it, so the run it waited for may start; it occurred when it was seated.
// Computer publishes it as Desk Assigned.
type DeskSeated struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	DeskID     string    `json:"desk_id"`
	ComputerID string    `json:"computer_id"`
	WorkID     string    `json:"work_id"`
}

func (DeskSeated) Kind() EventKind { return EventKindDeskSeated }
func (e DeskSeated) Key() string   { return e.DeskID }

// DeskVacated records that a Desk left; its Computer frees its room or its
// place in line.
type DeskVacated struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	DeskID     string    `json:"desk_id"`
	ComputerID string    `json:"computer_id"`
	WorkID     string    `json:"work_id"`
	Demand     Room      `json:"demand"`
	// Seated reports that the Desk held room when it left, rather than
	// waiting in line.
	Seated bool `json:"seated"`
}

func (DeskVacated) Kind() EventKind { return EventKindDeskVacated }
func (e DeskVacated) Key() string   { return e.DeskID }
