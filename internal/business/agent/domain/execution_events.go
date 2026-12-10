package domain

import "time"

// AgentWork changes its AgentExecution only
// through these. Each names the start it concerns by its admission time.
const (
	EventKindWorkStartAdmitted           EventKind = "agent.work.start_admitted"
	EventKindWorkStopRequested           EventKind = "agent.work.stop_requested"
	EventKindWorkComputeReleaseRequested EventKind = "agent.work.compute_release_requested"
)

// Execution reports (Execution reports rule): an AgentExecution reports what
// happened to its run and never changes its Work's lifecycle.
const (
	EventKindExecutionReady           EventKind = "agent.execution.ready"
	EventKindExecutionStartFailed     EventKind = "agent.execution.start_failed"
	EventKindExecutionStartRejected   EventKind = "agent.execution.start_rejected"
	EventKindExecutionStartAbandoned  EventKind = "agent.execution.start_abandoned"
	EventKindExecutionEnvironmentLost EventKind = "agent.execution.environment_lost"
	EventKindExecutionExited          EventKind = "agent.execution.exited"
	EventKindExecutionCheckoutsEnded  EventKind = "agent.execution.checkouts_ended"
	EventKindExecutionReleased        EventKind = "agent.execution.released"
)

// WorkStartAdmitted records an admitted start: its Desk on the Work's
// Computer, seated or waiting in its line. Its AgentExecution begins.
type WorkStartAdmitted struct {
	EventID         string    `json:"event_id"`
	OccurredAt      time.Time `json:"occurred_at"`
	WorkID          string    `json:"work_id"`
	StartAdmittedAt time.Time `json:"start_admitted_at"`
	DeskID          string    `json:"desk_id"`
	Waiting         bool      `json:"waiting"`
}

func (WorkStartAdmitted) Kind() EventKind   { return EventKindWorkStartAdmitted }
func (e WorkStartAdmitted) Key() string     { return e.WorkID }
func (e WorkStartAdmitted) eventID() string { return e.EventID }
func (e WorkStartAdmitted) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// WorkStopRequested records that the Work asks its Harness process to exit
// under its stop identity, with a Waiting Turn cancelled first when asked.
type WorkStopRequested struct {
	EventID           string    `json:"event_id"`
	OccurredAt        time.Time `json:"occurred_at"`
	WorkID            string    `json:"work_id"`
	StartAdmittedAt   time.Time `json:"start_admitted_at"`
	StopRequestID     string    `json:"stop_request_id"`
	CancelWaitingTurn bool      `json:"cancel_waiting_turn"`
}

func (WorkStopRequested) Kind() EventKind   { return EventKindWorkStopRequested }
func (e WorkStopRequested) Key() string     { return e.WorkID }
func (e WorkStopRequested) eventID() string { return e.EventID }
func (e WorkStopRequested) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// WorkComputeReleaseRequested records that the Work's execution ended by
// Cause, so its AgentExecution retires and releases what it owns.
type WorkComputeReleaseRequested struct {
	EventID         string          `json:"event_id"`
	OccurredAt      time.Time       `json:"occurred_at"`
	WorkID          string          `json:"work_id"`
	StartAdmittedAt time.Time       `json:"start_admitted_at"`
	Cause           RetirementCause `json:"cause"`
}

func (WorkComputeReleaseRequested) Kind() EventKind   { return EventKindWorkComputeReleaseRequested }
func (e WorkComputeReleaseRequested) Key() string     { return e.WorkID }
func (e WorkComputeReleaseRequested) eventID() string { return e.EventID }
func (e WorkComputeReleaseRequested) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionReady reports that the run became ready before its Startup
// Deadline.
type ExecutionReady struct {
	EventID         string    `json:"event_id"`
	OccurredAt      time.Time `json:"occurred_at"`
	WorkID          string    `json:"work_id"`
	StartAdmittedAt time.Time `json:"start_admitted_at"`
}

func (ExecutionReady) Kind() EventKind   { return EventKindExecutionReady }
func (e ExecutionReady) Key() string     { return e.WorkID }
func (e ExecutionReady) eventID() string { return e.EventID }
func (e ExecutionReady) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionStartFailed reports that the start missed its Startup Deadline;
// Reason names the earliest incomplete Required Startup Step.
type ExecutionStartFailed struct {
	EventID         string    `json:"event_id"`
	OccurredAt      time.Time `json:"occurred_at"`
	WorkID          string    `json:"work_id"`
	StartAdmittedAt time.Time `json:"start_admitted_at"`
	Reason          string    `json:"reason"`
}

func (ExecutionStartFailed) Kind() EventKind   { return EventKindExecutionStartFailed }
func (e ExecutionStartFailed) Key() string     { return e.WorkID }
func (e ExecutionStartFailed) eventID() string { return e.EventID }
func (e ExecutionStartFailed) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionStartRejected reports that the environment's creation was
// definitely refused or failed while nothing was bound; Reason names the
// cause when it is known.
type ExecutionStartRejected struct {
	EventID         string    `json:"event_id"`
	OccurredAt      time.Time `json:"occurred_at"`
	WorkID          string    `json:"work_id"`
	StartAdmittedAt time.Time `json:"start_admitted_at"`
	Reason          string    `json:"reason"`
}

func (ExecutionStartRejected) Kind() EventKind   { return EventKindExecutionStartRejected }
func (e ExecutionStartRejected) Key() string     { return e.WorkID }
func (e ExecutionStartRejected) eventID() string { return e.EventID }
func (e ExecutionStartRejected) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionStartAbandoned reports that the start never launched a Harness
// process and no longer can.
type ExecutionStartAbandoned struct {
	EventID         string    `json:"event_id"`
	OccurredAt      time.Time `json:"occurred_at"`
	WorkID          string    `json:"work_id"`
	StartAdmittedAt time.Time `json:"start_admitted_at"`
}

func (ExecutionStartAbandoned) Kind() EventKind   { return EventKindExecutionStartAbandoned }
func (e ExecutionStartAbandoned) Key() string     { return e.WorkID }
func (e ExecutionStartAbandoned) eventID() string { return e.EventID }
func (e ExecutionStartAbandoned) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionEnvironmentLost reports that the bound environment is no longer
// observed; Reason explains it when the environment authority knows why.
type ExecutionEnvironmentLost struct {
	EventID         string    `json:"event_id"`
	OccurredAt      time.Time `json:"occurred_at"`
	WorkID          string    `json:"work_id"`
	StartAdmittedAt time.Time `json:"start_admitted_at"`
	Reason          string    `json:"reason"`
}

func (ExecutionEnvironmentLost) Kind() EventKind   { return EventKindExecutionEnvironmentLost }
func (e ExecutionEnvironmentLost) Key() string     { return e.WorkID }
func (e ExecutionEnvironmentLost) eventID() string { return e.EventID }
func (e ExecutionEnvironmentLost) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionExited reports the acknowledged exit of the launched process;
// Ready tells whether the run had become ready.
type ExecutionExited struct {
	EventID         string      `json:"event_id"`
	OccurredAt      time.Time   `json:"occurred_at"`
	WorkID          string      `json:"work_id"`
	StartAdmittedAt time.Time   `json:"start_admitted_at"`
	Exit            HarnessExit `json:"exit"`
	Ready           bool        `json:"ready"`
}

func (ExecutionExited) Kind() EventKind   { return EventKindExecutionExited }
func (e ExecutionExited) Key() string     { return e.WorkID }
func (e ExecutionExited) eventID() string { return e.EventID }
func (e ExecutionExited) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionCheckoutsEnded reports that the run's checkout ended, with the
// outcome of each repository it checked out.
type ExecutionCheckoutsEnded struct {
	EventID         string               `json:"event_id"`
	OccurredAt      time.Time            `json:"occurred_at"`
	WorkID          string               `json:"work_id"`
	StartAdmittedAt time.Time            `json:"start_admitted_at"`
	Checkouts       []RepositoryCheckout `json:"checkouts"`
}

func (ExecutionCheckoutsEnded) Kind() EventKind   { return EventKindExecutionCheckoutsEnded }
func (e ExecutionCheckoutsEnded) Key() string     { return e.WorkID }
func (e ExecutionCheckoutsEnded) eventID() string { return e.EventID }
func (e ExecutionCheckoutsEnded) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// ExecutionReleasedEvent is the ExecutionReleased Domain Event: nothing the
// execution owned remains. The type is named apart from the Released state.
type ExecutionReleasedEvent struct {
	EventID         string    `json:"event_id"`
	OccurredAt      time.Time `json:"occurred_at"`
	WorkID          string    `json:"work_id"`
	StartAdmittedAt time.Time `json:"start_admitted_at"`
}

func (ExecutionReleasedEvent) Kind() EventKind   { return EventKindExecutionReleased }
func (e ExecutionReleasedEvent) Key() string     { return e.WorkID }
func (e ExecutionReleasedEvent) eventID() string { return e.EventID }
func (e ExecutionReleasedEvent) named(id string, at time.Time) Event {
	e.EventID, e.OccurredAt = id, at
	return e
}

// Reports rebuilds, from its facts, every report the execution made, in the
// order it made them, so a Work that missed one applies it again (Apply
// execution report, Confirm compute release).
func (e *AgentExecution) Reports() []Event {
	var reports []Event
	if e.Ready() && e.Outcome.StartFailure == "" {
		reports = append(reports, ExecutionReady{WorkID: e.WorkID, StartAdmittedAt: e.StartAdmittedAt})
	}
	if e.Outcome.StartFailure != "" {
		reports = append(reports, ExecutionStartFailed{WorkID: e.WorkID, StartAdmittedAt: e.StartAdmittedAt, Reason: e.Outcome.StartFailure})
	}
	if e.Outcome.Rejected {
		reports = append(reports, ExecutionStartRejected{WorkID: e.WorkID, StartAdmittedAt: e.StartAdmittedAt, Reason: e.Outcome.RejectionReason})
	}
	if e.Outcome.Abandoned {
		reports = append(reports, ExecutionStartAbandoned{WorkID: e.WorkID, StartAdmittedAt: e.StartAdmittedAt})
	}
	if e.Process.Exited {
		reports = append(reports, e.exitReport())
	}
	if e.Outcome.Lost {
		reports = append(reports, ExecutionEnvironmentLost{WorkID: e.WorkID, StartAdmittedAt: e.StartAdmittedAt, Reason: e.Outcome.LossReason})
	}
	if e.State == ExecutionReleased {
		reports = append(reports, ExecutionReleasedEvent{WorkID: e.WorkID, StartAdmittedAt: e.StartAdmittedAt})
	}
	return reports
}

func (e *AgentExecution) exitReport() ExecutionExited {
	return ExecutionExited{WorkID: e.WorkID, StartAdmittedAt: e.StartAdmittedAt, Exit: e.Process.Exit, Ready: e.Ready() && e.Outcome.StartFailure == ""}
}
