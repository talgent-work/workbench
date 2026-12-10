package domain

import (
	"errors"
	"strings"
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/google/uuid"
)

type EventKind = domainevent.Kind
type Event = domainevent.Event
type EventCollection = domainevent.Collection

func NewEventCollection() EventCollection { return domainevent.NewCollection() }

// unnamed is every Agent event: it carries its EventID and OccurredAt under
// the JSON names its Outbox record keeps. Every handler of the event runs
// after commit, at least once, and reads both from the event, never from
// the clock, so every retry of it has the same effect.
type unnamed interface {
	Event
	eventID() string
	named(eventID string, at time.Time) Event
}

// name gives a recorded event a new EventID, a UUIDv7, and occurred now,
// unless it has an EventID.
func name(event Event) Event {
	if e, ok := event.(unnamed); ok && e.eventID() == "" {
		return e.named(newEventID(), time.Now().UTC())
	}
	return event
}

// newEventID is the EventID of an event the Aggregate records: a UUIDv7, in
// recording order.
func newEventID() string { return uuid.Must(uuid.NewV7()).String() }

// settlementNamespace is the UUIDv5 namespace of input settlements. It never
// changes: a settlement recorded before and after a release keeps its
// EventID.
var settlementNamespace = uuid.MustParse("5f0c2a8e-4d6b-4e1f-9a43-7c2d8b1e6f90")

// settlementEventID names an input's settlement by what identifies it: the
// same on every recording, so its every dispatch publishes one message,
// which a consumer's Inbox applies once.
func settlementEventID(workID, inputID string, outcome InputOutcome) string {
	fact := strings.Join([]string{string(EventKindInputSettled), workID, inputID, string(outcome)}, "\x00")
	return uuid.NewSHA1(settlementNamespace, []byte(fact)).String()
}

const (
	EventKindWorkShareRevoked EventKind = "agent.work.share_revoked"
	EventKindWorkMadePrivate  EventKind = "agent.work.made_private"
	EventKindExecutionEnded   EventKind = "agent.work.execution_ended"
	EventKindClosing          EventKind = "agent.work.closing"
	EventKindClosed           EventKind = "agent.work.closed"
)

// WorkExecutionEnded records that a Work stopped or failed. A close request
// the Work kept while it was running can apply now.
type WorkExecutionEnded struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	WorkID     string    `json:"work_id"`
}

func (WorkExecutionEnded) Kind() EventKind   { return EventKindExecutionEnded }
func (e WorkExecutionEnded) Key() string     { return e.WorkID }
func (e WorkExecutionEnded) eventID() string { return e.EventID }
func (e WorkExecutionEnded) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// WorkClosingEntered records that a Work entered Closing; its input buffer is
// to be emptied (Closure admission order).
type WorkClosingEntered struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	WorkID     string    `json:"work_id"`
}

func (WorkClosingEntered) Kind() EventKind   { return EventKindClosing }
func (e WorkClosingEntered) Key() string     { return e.WorkID }
func (e WorkClosingEntered) eventID() string { return e.EventID }
func (e WorkClosingEntered) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// WorkClosedEvent is the WorkClosed Domain Event: a Work reached Closed and
// no Harness process remains, so Storage is asked once to reclaim a Cloud
// Work's Work Directories (Request Work reclamation). The type is named
// apart from the WorkClosed state.
type WorkClosedEvent struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	WorkID     string    `json:"work_id"`
	// Cloud reports a Work on a Cloud, which mounted Work Directories.
	Cloud bool `json:"cloud"`
}

func (WorkClosedEvent) Kind() EventKind   { return EventKindClosed }
func (e WorkClosedEvent) Key() string     { return e.WorkID }
func (e WorkClosedEvent) eventID() string { return e.EventID }
func (e WorkClosedEvent) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// WorkShareRevoked records that a reader no longer holds a Work Share; that
// reader's open message streams of the Work end immediately.
type WorkShareRevoked struct {
	EventID    string    `json:"event_id"`
	OccurredAt time.Time `json:"occurred_at"`
	WorkID     string    `json:"work_id"`
	ReaderID   string    `json:"reader_id"`
}

func (WorkShareRevoked) Kind() EventKind   { return EventKindWorkShareRevoked }
func (e WorkShareRevoked) Key() string     { return e.WorkID }
func (e WorkShareRevoked) eventID() string { return e.EventID }
func (e WorkShareRevoked) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// WorkMadePrivate records that a Work became private. Open message streams of
// readers other than its Owners and its Work Share holders end immediately.
type WorkMadePrivate struct {
	EventID        string    `json:"event_id"`
	OccurredAt     time.Time `json:"occurred_at"`
	WorkID         string    `json:"work_id"`
	Owners         []string  `json:"owners"`
	ShareReaderIDs []string  `json:"share_reader_ids"`
}

func (WorkMadePrivate) Kind() EventKind   { return EventKindWorkMadePrivate }
func (e WorkMadePrivate) Key() string     { return e.WorkID }
func (e WorkMadePrivate) eventID() string { return e.EventID }
func (e WorkMadePrivate) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

const EventKindInputSettled EventKind = "agent.work.input_settled"

// InputOutcome is how an input a caller delivered settled.
type InputOutcome string

const (
	// InputCompleted: a Turn processed it.
	InputCompleted InputOutcome = "completed"
	// InputAbandoned: the process ended before finishing it.
	InputAbandoned InputOutcome = "abandoned"
	// InputDropped: the Work closed before any Turn processed it.
	InputDropped InputOutcome = "dropped"
)

// ErrInvalidInputSettlement reports a settlement that names no Work or input,
// or an outcome Agent does not know.
var ErrInvalidInputSettlement = errors.New("agent: invalid input settlement")

// InputSettled records that one input a caller delivered settled, named by
// the caller's delivery identity; Agent publishes it as Platform Input
// Settled to that caller. Agent keeps no delivery record, so every accepted
// input that settles is reported and each caller recognizes its own.
type InputSettled struct {
	EventID    string       `json:"event_id"`
	OccurredAt time.Time    `json:"occurred_at"`
	WorkID     string       `json:"work_id"`
	InputID    string       `json:"input_id"`
	Outcome    InputOutcome `json:"outcome"`
}

func (InputSettled) Kind() EventKind   { return EventKindInputSettled }
func (e InputSettled) Key() string     { return e.WorkID }
func (e InputSettled) eventID() string { return e.EventID }
func (e InputSettled) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// Validate rejects a settlement no caller can recognize.
func (e InputSettled) Validate() error {
	if strings.TrimSpace(e.WorkID) == "" || strings.TrimSpace(e.InputID) == "" {
		return ErrInvalidInputSettlement
	}
	switch e.Outcome {
	case InputCompleted, InputAbandoned, InputDropped:
		return nil
	}
	return ErrInvalidInputSettlement
}

// SettleInput names the settlement of one input delivered to the Work, which
// occurred at at, for a settlement no change of the Work carries, such as one
// of an exiting process or of an input a closing Work dropped. Its EventID
// names the settlement by Work, input and outcome, so a retry that settles
// the input again, such as after a buffer drop that failed, records the same
// Domain Event, which its caller receives once.
func SettleInput(workID, inputID string, outcome InputOutcome, at time.Time) (InputSettled, error) {
	settled := InputSettled{EventID: settlementEventID(workID, inputID, outcome), OccurredAt: at.UTC(), WorkID: workID, InputID: inputID, Outcome: outcome}
	return settled, settled.Validate()
}

// RecordInputSettled records that one input delivered to the Work settled,
// with the change of the Work that settlement brings.
func (s *AgentWork) RecordInputSettled(inputID string, outcome InputOutcome, at time.Time) error {
	settled, err := SettleInput(s.ID, inputID, outcome, at)
	if err != nil {
		return err
	}
	s.record(settled)
	return nil
}
