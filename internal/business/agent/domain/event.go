package domain

import (
	"errors"
	"strings"
	"time"

	domainevent "github.com/go-jimu/components/event"

	"github.com/talgent-work/workbench/internal/pkg/occurrence"
)

type EventKind = domainevent.Kind
type Event = domainevent.Event
type EventCollection = domainevent.Collection

func NewEventCollection() EventCollection { return domainevent.NewCollection() }

// Occurrence names an event: its EventID, a UUIDv7 given when the Aggregate
// records it, and its OccurredAt. Every handler of the event runs after
// commit, at least once, and reads both from the event, never from the
// clock, so every retry of it has the same effect.
type Occurrence = occurrence.Occurrence

// unnamed is every Agent event: it takes the Occurrence its Aggregate gives
// it when recording it.
type unnamed interface {
	Event
	named(Occurrence) Event
}

// name gives a recorded event its Occurrence, now, unless it has one.
func name(event Event) Event {
	if e, ok := event.(unnamed); ok && occurrenceOf(event).EventID == "" {
		return e.named(occurrence.Now())
	}
	return event
}

// occurrenceOf reads the Occurrence an Agent event embeds.
func occurrenceOf(event Event) Occurrence {
	if e, ok := event.(interface{ Named() Occurrence }); ok {
		return e.Named()
	}
	return Occurrence{}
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
	Occurrence
	WorkID string `json:"work_id"`
}

func (WorkExecutionEnded) Kind() EventKind            { return EventKindExecutionEnded }
func (e WorkExecutionEnded) Key() string              { return e.WorkID }
func (e WorkExecutionEnded) named(o Occurrence) Event { e.Occurrence = o; return e }

// WorkClosingEntered records that a Work entered Closing; its input buffer is
// to be emptied (Closure admission order).
type WorkClosingEntered struct {
	Occurrence
	WorkID string `json:"work_id"`
}

func (WorkClosingEntered) Kind() EventKind            { return EventKindClosing }
func (e WorkClosingEntered) Key() string              { return e.WorkID }
func (e WorkClosingEntered) named(o Occurrence) Event { e.Occurrence = o; return e }

// WorkClosedEvent is the WorkClosed Domain Event: a Work reached Closed and
// no Harness process remains, so Storage is asked once to reclaim a Cloud
// Work's Work Directories (Request Work reclamation). The type is named
// apart from the WorkClosed state.
type WorkClosedEvent struct {
	Occurrence
	WorkID string `json:"work_id"`
	// Cloud reports a Work on a Cloud, which mounted Work Directories.
	Cloud bool `json:"cloud"`
}

func (WorkClosedEvent) Kind() EventKind            { return EventKindClosed }
func (e WorkClosedEvent) Key() string              { return e.WorkID }
func (e WorkClosedEvent) named(o Occurrence) Event { e.Occurrence = o; return e }

// WorkShareRevoked records that a reader no longer holds a Work Share; that
// reader's open message streams of the Work end immediately.
type WorkShareRevoked struct {
	Occurrence
	WorkID   string `json:"work_id"`
	ReaderID string `json:"reader_id"`
}

func (WorkShareRevoked) Kind() EventKind            { return EventKindWorkShareRevoked }
func (e WorkShareRevoked) Key() string              { return e.WorkID }
func (e WorkShareRevoked) named(o Occurrence) Event { e.Occurrence = o; return e }

// WorkMadePrivate records that a Work became private. Open message streams of
// readers other than its Owners and its Work Share holders end immediately.
type WorkMadePrivate struct {
	Occurrence
	WorkID         string   `json:"work_id"`
	Owners         []string `json:"owners"`
	ShareReaderIDs []string `json:"share_reader_ids"`
}

func (WorkMadePrivate) Kind() EventKind            { return EventKindWorkMadePrivate }
func (e WorkMadePrivate) Key() string              { return e.WorkID }
func (e WorkMadePrivate) named(o Occurrence) Event { e.Occurrence = o; return e }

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
	Occurrence
	WorkID  string       `json:"work_id"`
	InputID string       `json:"input_id"`
	Outcome InputOutcome `json:"outcome"`
}

func (InputSettled) Kind() EventKind            { return EventKindInputSettled }
func (e InputSettled) Key() string              { return e.WorkID }
func (e InputSettled) named(o Occurrence) Event { e.Occurrence = o; return e }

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
	settled := InputSettled{Occurrence: occurrence.Of(at, string(EventKindInputSettled), workID, inputID, string(outcome)), WorkID: workID, InputID: inputID, Outcome: outcome}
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
