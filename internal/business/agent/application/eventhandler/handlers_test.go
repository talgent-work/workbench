package eventhandler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-jimu/components/event/outbox"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// coordination records each use case a Policy delegated to and answers err.
type coordination struct {
	calls []string
	err   error
}

func (c *coordination) record(use, workID string) error {
	c.calls = append(c.calls, use+":"+workID)
	return c.err
}

func (c *coordination) BeginExecution(_ context.Context, workID string) error {
	return c.record("begin", workID)
}
func (c *coordination) RequestProcessExit(_ context.Context, workID string) error {
	return c.record("exit", workID)
}
func (c *coordination) RetireExecution(_ context.Context, workID string) error {
	return c.record("retire", workID)
}
func (c *coordination) ApplyExecutionReports(_ context.Context, workID string) error {
	return c.record("reports", workID)
}
func (c *coordination) RecordCheckouts(_ context.Context, workID string) error {
	return c.record("checkouts", workID)
}

// Each Policy delegates once, to its use case, for the Work its event names;
// the use case reads current state, so a repeated event delegates the same
// call and changes nothing more.
func TestEachPolicyDelegatesToItsUseCaseForTheWorkItsEventNames(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	c := &coordination{}
	reports := eventhandler.NewApplyExecutionReport(c)
	runs := []struct {
		want string
		run  func() error
	}{
		{"begin:w", func() error {
			return eventhandler.NewBeginExecution(c).Handle(ctx, domain.WorkStartAdmitted{WorkID: "w", StartAdmittedAt: at})
		}},
		{"exit:w", func() error {
			return eventhandler.NewRequestProcessExit(c).Handle(ctx, domain.WorkStopRequested{WorkID: "w", StartAdmittedAt: at})
		}},
		{"retire:w", func() error {
			return eventhandler.NewRetireExecution(c).Handle(ctx, domain.WorkComputeReleaseRequested{WorkID: "w", StartAdmittedAt: at})
		}},
		{"reports:w", func() error { return reports.Ready(ctx, domain.ExecutionReady{WorkID: "w"}) }},
		{"reports:w", func() error { return reports.StartFailed(ctx, domain.ExecutionStartFailed{WorkID: "w"}) }},
		{"reports:w", func() error { return reports.StartRejected(ctx, domain.ExecutionStartRejected{WorkID: "w"}) }},
		{"reports:w", func() error { return reports.StartAbandoned(ctx, domain.ExecutionStartAbandoned{WorkID: "w"}) }},
		{"reports:w", func() error { return reports.EnvironmentLost(ctx, domain.ExecutionEnvironmentLost{WorkID: "w"}) }},
		{"reports:w", func() error { return reports.Exited(ctx, domain.ExecutionExited{WorkID: "w"}) }},
		{"checkouts:w", func() error {
			return eventhandler.NewRecordCheckouts(c).Handle(ctx, domain.ExecutionCheckoutsEnded{WorkID: "w"})
		}},
		{"reports:w", func() error {
			return eventhandler.NewConfirmComputeRelease(c).Handle(ctx, domain.ExecutionReleasedEvent{WorkID: "w"})
		}},
	}
	for _, run := range runs {
		c.calls = nil
		require.NoError(t, run.run())
		require.NoError(t, run.run(), "a repeated event is handled again")
		require.Equal(t, []string{run.want, run.want}, c.calls)
	}
}

// A use case's failure goes back to the Relay, which retries it; a Work that
// no longer exists fails the record, since every retry finds it gone.
func TestAPolicyReturnsItsDisposition(t *testing.T) {
	ctx := context.Background()
	c := &coordination{err: domain.ErrConcurrentModification}
	begin := eventhandler.NewBeginExecution(c)
	err := begin.Handle(ctx, domain.WorkStartAdmitted{WorkID: "w"})
	require.ErrorIs(t, err, domain.ErrConcurrentModification)
	require.NotErrorIs(t, err, outbox.ErrPermanent, "a concurrent change is retried")

	c.err = domain.ErrWorkNotFound
	err = begin.Handle(ctx, domain.WorkStartAdmitted{WorkID: "w"})
	require.ErrorIs(t, err, outbox.ErrPermanent)
	require.ErrorIs(t, err, domain.ErrWorkNotFound)
}

// recovery records the recovery use cases the closure handlers delegated to.
type recovery struct {
	woken     []string
	reclaimed []string
	err       error
}

func (r *recovery) WakeWork(_ context.Context, workID string) error {
	r.woken = append(r.woken, workID)
	return r.err
}

func (r *recovery) RequestWorkReclamation(_ context.Context, workID string) error {
	r.reclaimed = append(r.reclaimed, workID)
	return r.err
}

// The consequences of closing a Work wake its recovery, and WorkClosed
// requests its reclamation; a failure to queue goes back to the Relay.
func TestClosingAWorkWakesItsRecoveryAndRequestsItsReclamation(t *testing.T) {
	ctx := context.Background()
	r := &recovery{}
	closures := eventhandler.NewWorkClosures(r)
	require.NoError(t, closures.ExecutionEnded(ctx, domain.WorkExecutionEnded{WorkID: "w1"}))
	require.NoError(t, closures.ClosingEntered(ctx, domain.WorkClosingEntered{WorkID: "w2"}))
	require.Equal(t, []string{"w1", "w2"}, r.woken)
	closed := domain.WorkClosedEvent{WorkID: "w1", Cloud: true}
	require.NoError(t, eventhandler.NewWorkReclamations(r).Handle(ctx, closed))
	require.NoError(t, eventhandler.NewWorkReclamations(r).Handle(ctx, domain.WorkClosedEvent{WorkID: "managed"}))
	require.Equal(t, []string{"w1"}, r.reclaimed, "a Work on a Managed Computer requests no reclamation")

	r.err = errors.New("queue unavailable")
	require.ErrorIs(t, closures.ClosingEntered(ctx, domain.WorkClosingEntered{WorkID: "w2"}), r.err)
	err := eventhandler.NewWorkReclamations(r).Handle(ctx, closed)
	require.ErrorIs(t, err, r.err)
	require.NotErrorIs(t, err, outbox.ErrPermanent)
}

// withdrawals records the stream access the handlers ended.
type withdrawals struct {
	revoked []domain.WorkShareRevoked
	private []domain.WorkMadePrivate
	err     error
}

func (w *withdrawals) EndRevokedReader(_ context.Context, revoked domain.WorkShareRevoked) error {
	w.revoked = append(w.revoked, revoked)
	return w.err
}

func (w *withdrawals) EndUnretainedReaders(_ context.Context, private domain.WorkMadePrivate) error {
	w.private = append(w.private, private)
	return w.err
}

// A revoked share and a Work made private each end stream access once per
// run; a failure to reach the streams goes back to the Relay.
func TestRevokedAccessEndsTheReadersStreams(t *testing.T) {
	ctx := context.Background()
	w := &withdrawals{}
	handlers := eventhandler.NewWorkAccessWithdrawals(w)
	revoked := domain.WorkShareRevoked{WorkID: "w", ReaderID: "reader"}
	private := domain.WorkMadePrivate{WorkID: "w", Owners: []string{"owner"}}
	require.NoError(t, handlers.ShareRevoked(ctx, revoked))
	require.NoError(t, handlers.MadePrivate(ctx, private))
	require.Equal(t, []domain.WorkShareRevoked{revoked}, w.revoked)
	require.Equal(t, []domain.WorkMadePrivate{private}, w.private)
	w.err = errors.New("nats unavailable")
	require.ErrorIs(t, handlers.ShareRevoked(ctx, revoked), w.err)
}
