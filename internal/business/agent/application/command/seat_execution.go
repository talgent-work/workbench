package command

import (
	"context"
	"errors"
	"time"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// MessageInbox applies an Integration Message once per consumer: fn runs in a
// transaction of Agent's database that also records the consumer and the
// message's ID, and a message already recorded runs nothing.
type MessageInbox interface {
	Within(ctx context.Context, consumer, messageID string, fn func(context.Context) error) (duplicate bool, err error)
}

// SeatExecutionConsumer names the seating's Inbox records.
const SeatExecutionConsumer = "agent.seat-execution"

// seatAttempts bounds the seatings tried for one report: one that lost a
// concurrent change of the execution, such as its Work's exit request, is
// tried again at once, and one whose Desk no execution holds yet after the
// handler's notHeldWait. Each runs in a transaction of its own, which sees
// what committed meanwhile.
const seatAttempts = 3

// SeatExecutionHandler seats a Queued execution once Computer seated its Desk
// (Seat execution). The execution's reconciliation recovers a Desk Assigned
// this misses by asking Computer.
type SeatExecutionHandler struct {
	now         func() time.Time
	executions  domain.AgentExecutionRepository
	inbox       MessageInbox
	tx          Transactions
	notHeldWait time.Duration
}

// NewSeatExecutionHandler waits notHeldWait before seating again a Desk no
// execution holds yet, which gives the start that took it time to commit.
func NewSeatExecutionHandler(now func() time.Time, executions domain.AgentExecutionRepository, inbox MessageInbox, tx Transactions, notHeldWait time.Duration) *SeatExecutionHandler {
	return &SeatExecutionHandler{now: now, executions: executions, inbox: inbox, tx: tx, notHeldWait: notHeldWait}
}

// ErrDeskNotHeld reports a seated Desk no execution of the Work holds as it
// is now visible: the start that took the Desk, or its execution, may not be
// committed yet, or the fact may name a Desk of an earlier start.
var ErrDeskNotHeld = errors.New("agent: the Work does not hold the seated Desk")

// DeskSeated is Computer's report that it seated a Work's Desk; Reference is
// the report's message ID.
type DeskSeated struct {
	Reference string
	WorkID    string
	DeskID    string
	SeatedAt  time.Time
}

// DeskAssigned seats the Work's execution holding the Desk, its Startup
// Deadline counting from SeatedAt, when its Computer seated it; one Computer
// did not time counts from now. The seating and its Inbox record commit
// together, so a repeated report changes nothing. A seating is tried a
// bounded number of times; a Desk no execution holds by then fails with
// ErrDeskNotHeld, which no later attempt is expected to change: the report
// may name a Desk of an earlier start, and the execution's reconciliation
// finds a seated Desk this report missed.
func (h *SeatExecutionHandler) DeskAssigned(ctx context.Context, seated DeskSeated) error {
	var err error
	for attempt := range seatAttempts {
		if attempt > 0 && errors.Is(err, ErrDeskNotHeld) {
			if waitErr := wait(ctx, h.notHeldWait); waitErr != nil {
				return errors.Join(err, waitErr)
			}
		}
		_, err = h.inbox.Within(ctx, SeatExecutionConsumer, seated.Reference, func(ctx context.Context) error {
			return h.seat(ctx, seated)
		})
		if !errors.Is(err, domain.ErrConcurrentModification) && !errors.Is(err, ErrDeskNotHeld) {
			return err
		}
	}
	return err
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *SeatExecutionHandler) seat(ctx context.Context, seated DeskSeated) error {
	execution, err := h.executions.Latest(ctx, seated.WorkID)
	if errors.Is(err, domain.ErrExecutionNotFound) {
		return errors.Join(ErrDeskNotHeld, err)
	}
	if err != nil {
		return err
	}
	if !execution.HoldsDesk(seated.DeskID) {
		return ErrDeskNotHeld
	}
	seatedAt := seated.SeatedAt
	if seatedAt.IsZero() {
		seatedAt = h.now()
	}
	changed, err := execution.Seat(seatedAt)
	if err != nil || !changed {
		return err
	}
	return SaveExecution(ctx, h.tx, h.executions, execution)
}
