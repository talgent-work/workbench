// Package scopemaintenance keeps each Active authorization's observed access
// scope current: a periodic scan schedules observations of scopes older than a
// day, and Provider notifications schedule the affected ones.
package scopemaintenance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	componenttask "github.com/go-jimu/components/task"

	"github.com/talgent-work/workbench/internal/business/marketplace/application"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/query"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
)

const (
	// ScanInterval is how often the scan looks for stale scopes; Staleness is
	// how old a scope may be before the daily reconciliation observes it again.
	ScanInterval = time.Hour
	Staleness    = 24 * time.Hour
	scanBatch    = 200
)

// ErrInvalidPayload refuses an observation naming no authorization.
var ErrInvalidPayload = errors.New("scope maintenance: invalid payload")

// observationWindow groups the observation requests for one authorization: the
// requests of one window share one task, which runs after the window closes,
// so a request arriving while an observation runs gets a later one.
const observationWindow = 5 * time.Second

// Scheduler enqueues observations, one per authorization and window.
type Scheduler struct {
	enqueuer componenttask.Enqueuer
	now      func() time.Time
}

func NewScheduler(enqueuer componenttask.Enqueuer) *Scheduler {
	return &Scheduler{enqueuer: enqueuer, now: time.Now}
}

func (s *Scheduler) ScheduleAccessScopeObservation(ctx context.Context, authorizationID string) error {
	if strings.TrimSpace(authorizationID) == "" {
		return ErrInvalidPayload
	}
	now := s.now()
	window := now.Truncate(observationWindow)
	key := fmt.Sprintf("access-scope:%s:%d", authorizationID, window.Unix())
	task, err := marketplacetask.NewObserveAccessScope(authorizationID, key)
	if err != nil {
		return err
	}
	return s.enqueuer.Enqueue(ctx, task,
		componenttask.WithProcessAt(window.Add(observationWindow)),
		componenttask.WithMaxRetry(5),
		componenttask.WithTimeout(5*time.Minute),
	)
}

// ReconcileScan is the daily reconciliation: it schedules every Active
// authorization whose scope is older than Staleness, or never observed,
// correcting reach that a lost Provider notification left stale.
type ReconcileScan struct {
	candidates query.ProviderAuthorizationQueryRepository
	scheduler  application.MarketplaceTaskQueuePort
	now        func() time.Time
}

func NewReconcileScan(candidates query.ProviderAuthorizationQueryRepository, scheduler application.MarketplaceTaskQueuePort, now func() time.Time) *ReconcileScan {
	if now == nil {
		now = time.Now
	}
	return &ReconcileScan{candidates: candidates, scheduler: scheduler, now: now}
}

// ScheduleStaleObservations schedules an observation of each stale scope.
func (p *ReconcileScan) ScheduleStaleObservations(ctx context.Context) error {
	ids, err := p.candidates.ListScopeObservationCandidates(ctx, p.now().Add(-Staleness), scanBatch)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := p.scheduler.ScheduleAccessScopeObservation(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
