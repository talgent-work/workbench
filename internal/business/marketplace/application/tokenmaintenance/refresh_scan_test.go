package tokenmaintenance

import (
	"context"
	"errors"
	"testing"
	"time"

	componenttask "github.com/go-jimu/components/task"

	marketplacetaskv1 "github.com/talgent-work/workbench/gen/marketplace/task/v1"
	"github.com/talgent-work/workbench/internal/business/marketplace/application/query"
	marketplacetask "github.com/talgent-work/workbench/internal/business/marketplace/application/task"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// The scan must enqueue only active authorizations whose access token expires
// inside the proactive window, and task payloads must carry identifiers only.
func TestRefreshScan_EnqueuesOnlyActiveNearExpiryAuthorizations(t *testing.T) {
	now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)
	near := testAuthorization("auth-near", "user-1", now.Add(20*time.Minute), domain.ProviderAuthorizationActive)
	near.LastCheckedAt = now.Add(-10 * time.Minute)
	far := testAuthorization("auth-far", "user-1", now.Add(2*time.Hour), domain.ProviderAuthorizationActive)
	far.LastCheckedAt = now.Add(-10 * time.Minute)
	reconnect := testAuthorization("auth-reconnect", "user-1", now.Add(20*time.Minute), domain.ProviderAuthorizationReconnectRequired)
	reconnect.LastCheckedAt = now.Add(-10 * time.Minute)
	auths := &fakeAuthorizationRepository{
		refreshCandidates: []*domain.ProviderAuthorization{near, far, reconnect},
	}
	enqueuer := &fakeMaintenanceEnqueuer{}
	scan := NewRefreshScan(auths, auths, enqueuer, Config{
		ProactiveRefreshWindow: Duration(30 * time.Minute),
		BatchSize:              100,
	}, func() time.Time { return now })

	if err := scan.ScheduleRefreshes(context.Background()); err != nil {
		t.Fatalf("ScheduleRefreshes: %v", err)
	}
	if !auths.listCutoff.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("candidate cutoff=%s, want %s", auths.listCutoff, now.Add(30*time.Minute))
	}
	if got := len(enqueuer.refreshes); got != 1 {
		t.Fatalf("refresh tasks=%d, want 1: %+v", got, enqueuer.refreshes)
	}
	payload := enqueuer.refreshes[0]
	if payload.GetAuthorizationId() != "auth-near" || payload.GetReason() != ReasonAccessExpiring {
		t.Fatalf("payload=%+v", payload)
	}
	if payload.GetDeadlineUnixMs() != near.ExpiresAt.UnixMilli() {
		t.Fatalf("deadline missing in payload: %+v", payload)
	}
}

func TestRefreshScanRechecksCurrentAuthorizationAfterCandidateSelection(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	for _, state := range []string{"renewed", "revoked", "reconnect_required", "removed"} {
		t.Run(state, func(t *testing.T) {
			selected := testAuthorization("candidate", "owner", now, domain.ProviderAuthorizationActive)
			repository := &fakeAuthorizationRepository{
				refreshCandidates: []*domain.ProviderAuthorization{selected},
				byID:              map[string]*domain.ProviderAuthorization{},
			}
			if state != "removed" {
				current := testAuthorization("candidate", "owner", now, domain.ProviderAuthorizationActive)
				switch state {
				case "renewed":
					current.ExpiresAt = now.Add(2 * time.Hour)
					current.LastCheckedAt = now
				case "revoked":
					if err := current.MarkRevoked(now); err != nil {
						t.Fatal(err)
					}
				case "reconnect_required":
					if err := current.MarkReconnectRequired("invalid_grant", "reauthorization required", now); err != nil {
						t.Fatal(err)
					}
				}
				repository.byID[current.ID] = current
			}
			enqueuer := &fakeMaintenanceEnqueuer{}
			scan := NewRefreshScan(repository, repository, enqueuer, Config{}, func() time.Time { return now })
			if err := scan.ScheduleRefreshes(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(enqueuer.refreshes) != 0 {
				t.Fatalf("outdated candidate scheduled maintenance after %s", state)
			}
		})
	}
}

func TestRefreshScanPropagatesReadFailuresWithoutScheduling(t *testing.T) {
	for _, stage := range []string{"query", "load"} {
		t.Run(stage, func(t *testing.T) {
			now := time.Now().UTC()
			failure := errors.New("temporary persistence failure")
			repository := &fakeAuthorizationRepository{refreshCandidates: []*domain.ProviderAuthorization{
				testAuthorization("candidate", "owner", now, domain.ProviderAuthorizationActive),
			}}
			if stage == "query" {
				repository.queryError = failure
			} else {
				repository.loadError = failure
			}
			enqueuer := &fakeMaintenanceEnqueuer{}
			scan := NewRefreshScan(repository, repository, enqueuer, Config{}, func() time.Time { return now })
			if err := scan.ScheduleRefreshes(t.Context()); !errors.Is(err, failure) {
				t.Fatalf("lost read failure: %v", err)
			}
			if len(enqueuer.refreshes) != 0 {
				t.Fatal("scheduled from an unverified candidate")
			}
		})
	}
}

type fakeAuthorizationRepository struct {
	// The selections the refresh scan does not use stay unimplemented.
	query.ProviderAuthorizationQueryRepository
	queryError, loadError error
	refreshCandidates     []*domain.ProviderAuthorization
	listCutoff            time.Time
	leaseCutoff           time.Time
	byID                  map[string]*domain.ProviderAuthorization
}

func (r *fakeAuthorizationRepository) Save(context.Context, *domain.ProviderAuthorization) error {
	return nil
}

func (r *fakeAuthorizationRepository) Get(_ context.Context, id string) (*domain.ProviderAuthorization, error) {
	if r.loadError != nil {
		return nil, r.loadError
	}
	auth, ok := r.byID[id]
	if r.byID == nil {
		for _, candidate := range r.refreshCandidates {
			if candidate != nil && candidate.ID == id {
				return candidate, nil
			}
		}
	}
	if !ok {
		return nil, domain.ErrProviderNotFound
	}
	return auth, nil
}

func (r *fakeAuthorizationRepository) GetByOwnerAndProvider(context.Context, string, domain.Provider) (*domain.ProviderAuthorization, error) {
	return nil, domain.ErrProviderNotFound
}

func (r *fakeAuthorizationRepository) ListScopeObservationCandidates(context.Context, time.Time, int) ([]string, error) {
	return nil, nil
}

func (r *fakeAuthorizationRepository) ListRefreshCandidates(_ context.Context, refreshCutoff, leaseCutoff time.Time, _ int) ([]string, error) {
	if r.queryError != nil {
		return nil, r.queryError
	}
	r.listCutoff = refreshCutoff
	r.leaseCutoff = leaseCutoff
	ids := make([]string, 0, len(r.refreshCandidates))
	for _, candidate := range r.refreshCandidates {
		if candidate != nil {
			ids = append(ids, candidate.ID)
		}
	}
	return ids, nil
}

func (r *fakeAuthorizationRepository) AcquireCredentialLease(context.Context, *domain.ProviderAuthorization, string, time.Time, time.Time) (*domain.ProviderAuthorization, error) {
	return nil, domain.ErrConcurrentModification
}

type fakeMaintenanceEnqueuer struct {
	refreshes []*marketplacetaskv1.RefreshAuthorizationTaskV1
	err       error
}

func (e *fakeMaintenanceEnqueuer) Enqueue(_ context.Context, task componenttask.Task, _ ...componenttask.EnqueueOption) error {
	if e.err != nil {
		return e.err
	}
	switch task.Kind() {
	case marketplacetask.RefreshAuthorization.Kind:
		payload := &marketplacetaskv1.RefreshAuthorizationTaskV1{}
		if err := componenttask.DecodeProto(task, payload); err != nil {
			return err
		}
		e.refreshes = append(e.refreshes, payload)
	}
	return nil
}

func testAuthorization(id, owner string, expiresAt time.Time, status domain.ProviderAuthorizationStatus) *domain.ProviderAuthorization {
	return &domain.ProviderAuthorization{
		ID:       id,
		OwnerID:  owner,
		Provider: domain.ProviderGitHub,
		Status:   status,
		Version:  1,

		ExternalAccount: domain.ExternalAccount{
			ProviderAccountID: owner + "-github",
			ProviderLogin:     owner,
		},

		CredentialSet: domain.CredentialSet{
			AccessTokenCiphertext:  "access",
			RefreshTokenCiphertext: "refresh",
			ExpiresAt:              expiresAt,
			RefreshTokenExpiresAt:  expiresAt.Add(time.Hour),
		},
	}
}
