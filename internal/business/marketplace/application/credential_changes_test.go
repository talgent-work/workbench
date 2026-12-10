package application

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/event/outbox/outboxtest"
	"github.com/go-jimu/components/transaction"
	"github.com/go-jimu/components/transaction/transactiontest"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/testsupport/relaytest"
)

type failingSave struct{ AuthorizationStore }

func (failingSave) Save(context.Context, *domain.ProviderAuthorization) error {
	return errors.New("mysql unavailable")
}

// unrecorded is an Outbox whose dispatch fails after it ran, as one that
// cannot record the events does.
type unrecorded struct{ *outbox.Outbox }

func (u unrecorded) DispatchAll(ctx context.Context, events []domainevent.Event) error {
	if err := u.Outbox.DispatchAll(ctx, events); err != nil {
		return err
	}
	return errors.New("events not recorded")
}

// marketplaceOutbox is Marketplace's Outbox, with its publications bound, on
// an in-memory store whose transactions driver records how each ended.
func marketplaceOutbox(t *testing.T) (*transactiontest.Driver, *transaction.Manager, *outboxtest.Store, *outbox.Outbox) {
	t.Helper()
	driver := &transactiontest.Driver{}
	manager, err := transaction.NewManager(driver)
	require.NoError(t, err)
	store := &outboxtest.Store{Manager: manager}
	ob, err := outbox.New(store, outbox.NewRegistry(), outbox.WithLogger(slog.New(slog.DiscardHandler)))
	require.NoError(t, err)
	require.NoError(t, publication.Bind(ob, &relaytest.Published{}))
	return driver, manager, store, ob
}

// A credential change commits with the authorization holding it, in one
// transaction, and is recorded once: an unsaved change records nothing.
func TestCredentialChangesAreRecordedWithTheirSave(t *testing.T) {
	ctx := context.Background()
	driver, manager, records, ob := marketplaceOutbox(t)
	repository := &fakeAuthorizationRepository{authorizations: map[string]*domain.ProviderAuthorization{}}
	store := NewCredentialChangeDispatch(repository, manager, ob)
	auth := mustAuthorization(t, "owner", "octocat")
	require.NoError(t, store.Save(ctx, auth))
	require.Empty(t, records.Records(), "saving without a change records nothing")

	require.NoError(t, auth.MarkRevoked(time.Now()))
	require.Error(t, NewCredentialChangeDispatch(failingSave{repository}, manager, ob).Save(ctx, auth))
	require.Equal(t, transactiontest.RolledBack, driver.Last().State())
	require.Empty(t, records.Records(), "an unsaved change is not recorded")

	require.NoError(t, store.Save(ctx, auth))
	require.Equal(t, transactiontest.Committed, driver.Last().State(), "the save and its record commit together")
	recorded := records.Records()
	require.Len(t, recorded, 1)
	require.Equal(t, publication.CredentialChanged, recorded[0].Handler)
	require.NoError(t, store.Save(ctx, auth))
	require.Len(t, records.Records(), 1, "a saved change is recorded once")
}

// A change whose events cannot be recorded rolls back with them.
func TestACredentialChangeRollsBackWhenItsEventsAreNotRecorded(t *testing.T) {
	ctx := context.Background()
	driver, manager, records, ob := marketplaceOutbox(t)
	repository := &fakeAuthorizationRepository{authorizations: map[string]*domain.ProviderAuthorization{}}
	auth := mustAuthorization(t, "owner", "octocat")
	require.NoError(t, auth.MarkRevoked(time.Now()))

	require.Error(t, NewCredentialChangeDispatch(repository, manager, unrecorded{ob}).Save(ctx, auth))
	require.Equal(t, transactiontest.RolledBack, driver.Last().State(), "the save rolls back")
	require.Empty(t, records.Records())
}
