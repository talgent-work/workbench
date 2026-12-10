package tokenmaintenance

import (
	"context"
	"errors"
	"time"

	componenttask "github.com/go-jimu/components/task"

	"github.com/talgent-work/workbench/internal/business/marketplace/application/query"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// RefreshScan schedules the renewal of every Active authorization whose
// credential expires within the proactive window.
type RefreshScan struct {
	authorizations domain.ProviderAuthorizationRepository
	candidates     query.ProviderAuthorizationQueryRepository
	enqueuer       componenttask.Enqueuer
	cfg            Config
	now            func() time.Time
}

func NewRefreshScan(
	authorizations domain.ProviderAuthorizationRepository,
	candidates query.ProviderAuthorizationQueryRepository,
	enqueuer componenttask.Enqueuer,
	cfg Config,
	now func() time.Time,
) *RefreshScan {
	if now == nil {
		now = time.Now
	}
	normalized, err := cfg.Normalize()
	if err != nil {
		normalized = Config{
			ScanInterval:           Duration(defaultScanInterval),
			ProactiveRefreshWindow: Duration(defaultProactiveRefreshWindow),
			BatchSize:              defaultBatchSize,
		}
	}
	return &RefreshScan{
		authorizations: authorizations,
		candidates:     candidates,
		enqueuer:       enqueuer,
		cfg:            normalized,
		now:            now,
	}
}

// ScheduleRefreshes schedules a renewal of each candidate still Active and
// still due when it is read again.
func (s *RefreshScan) ScheduleRefreshes(ctx context.Context) error {
	now := s.now().UTC()
	window := s.cfg.ProactiveRefreshWindow.Duration()
	candidates, err := s.candidates.ListRefreshCandidates(ctx, now.Add(window), now, s.cfg.BatchSize)
	if err != nil {
		return err
	}
	for _, id := range candidates {
		auth, err := s.authorizations.Get(ctx, id)
		if errors.Is(err, domain.ErrProviderNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if auth.Status != domain.ProviderAuthorizationActive || !auth.NeedsRefresh(now, window) {
			continue
		}
		deadlineUnixMS := now.Add(window).UnixMilli()
		if !auth.ExpiresAt.IsZero() {
			deadlineUnixMS = auth.ExpiresAt.UTC().UnixMilli()
		}
		renewal, err := marketplacetask.NewRefreshAuthorization(auth.ID, deadlineUnixMS, ReasonAccessExpiring)
		if err != nil {
			return err
		}
		if err := s.enqueuer.Enqueue(ctx, renewal, AuthorizationTaskEnqueueOptions(auth.ID, s.cfg)...); err != nil {
			return err
		}
	}
	return nil
}
