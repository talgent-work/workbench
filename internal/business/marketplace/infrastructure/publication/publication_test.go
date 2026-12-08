package publication_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-jimu/components/event"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"

	marketplaceintegrationv1 "github.com/talgent-work/contracts/gen/go/marketplace/integration/v1"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
	"github.com/talgent-work/workbench/internal/business/marketplace/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/testsupport/publicationtest"
)

// renewing renews every credential it is asked to.
type renewing struct {
	domain.ProviderAuthorizationPort
}

func (renewing) Renew(_ context.Context, current domain.CredentialSet) (domain.CredentialRenewal, error) {
	current.AccessTokenCiphertext = "renewed"
	current.ExpiresAt = time.Now().Add(8 * time.Hour)
	return domain.CredentialRenewal{Credentials: current}, nil
}

func authorization(t *testing.T, expiresAt time.Time) *domain.ProviderAuthorization {
	t.Helper()
	auth, err := domain.NewProviderAuthorization(domain.ProviderAuthorizationInput{
		OwnerID: "user-1", Provider: domain.ProviderGitHub, ProviderAccountID: "123", ProviderLogin: "octocat",
		AccessTokenCiphertext: "access", RefreshTokenCiphertext: "refresh", ExpiresAt: expiresAt,
		RefreshTokenExpiresAt: expiresAt.Add(24 * time.Hour),
	})
	require.NoError(t, err)
	return auth
}

// recorded returns the one credential change the authorization recorded.
func recorded(t *testing.T, auth *domain.ProviderAuthorization) domain.CredentialChanged {
	t.Helper()
	events := auth.Events()
	require.Len(t, events, 1)
	return events[0].(domain.CredentialChanged)
}

// Every credential change the authorization records is published as one
// Credential Changed, keyed by the authorization, under the event's
// identity and time, so every retry is the same message; it names the
// authorization and the change, never credentials.
func TestEveryCredentialChangeIsPublishedFromTheAuthorization(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

	renewed := authorization(t, now.Add(-time.Minute))
	require.NoError(t, renewed.RenewCredentials(context.Background(), now, 5*time.Minute, false, renewing{}))
	reconnect := authorization(t, now.Add(time.Hour))
	require.NoError(t, reconnect.MarkReconnectRequired("github_reconnect_required", "reauthorize", now))
	reauthorized := authorization(t, now.Add(time.Hour))
	require.NoError(t, reauthorized.MarkReconnectRequired("github_reconnect_required", "reauthorize", now))
	reauthorized.Events()
	require.NoError(t, reauthorized.ReplaceWith(domain.ProviderAuthorizationInput{OwnerID: "user-1", Provider: domain.ProviderGitHub,
		ProviderAccountID: "123", ProviderLogin: "octocat", AccessTokenCiphertext: "again", RefreshTokenCiphertext: "refresh"}))
	revoked := authorization(t, now.Add(time.Hour))
	require.NoError(t, revoked.MarkRevoked(now))

	published := map[domain.CredentialChange]marketplaceintegrationv1.CredentialChange{}
	for _, auth := range []*domain.ProviderAuthorization{renewed, reconnect, reauthorized, revoked} {
		changed := recorded(t, auth)
		msg := relay.Publish(t, publication.CredentialChanged, changed)
		relay.PublishTwice(t, publication.CredentialChanged, changed)

		require.Equal(t, auth.ID, msg.Key(), "one authorization's changes stay in order")
		require.Equal(t, changed.OccurredAt, msg.OccurredAt())
		require.NotEmpty(t, msg.ID(), "the message ID is the event's Delivery key")
		payload, ok := msg.Payload().(*marketplaceintegrationv1.CredentialChangedV1)
		require.True(t, ok)
		require.Equal(t, changed.EventID, payload.GetEventId())
		require.Equal(t, changed.OccurredAt, payload.GetOccurredAt().AsTime())
		require.Equal(t, auth.ID, payload.GetAuthorizationId())
		published[changed.Change] = payload.GetChange()
	}
	require.Equal(t, publication.Changes(), published, "renewed, reconnect required, reauthorized and revoked each publish their change")
	require.Equal(t, []string{publication.CredentialChanged}, relay.Handlers(), "every message Marketplace publishes is bound")

	fields := (&marketplaceintegrationv1.CredentialChangedV1{}).ProtoReflect().Descriptor().Fields()
	var names []protoreflect.Name
	for i := range fields.Len() {
		names = append(names, fields.Get(i).Name())
	}
	require.ElementsMatch(t, []protoreflect.Name{"event_id", "occurred_at", "authorization_id", "change"}, names, "no credential material travels")
}

// A change consumers have no value for is refused at dispatch, so its save
// rolls back instead of publishing a change nobody can act on.
func TestAnUnknownCredentialChangeIsRefusedAtDispatch(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	unknown := domain.CredentialChanged{Occurrence: domain.Occurrence{EventID: "event", OccurredAt: time.Now()}, AuthorizationID: "authorization", Change: "forgotten"}
	err := relay.Manager.Within(context.Background(), func(ctx context.Context) error {
		return relay.Outbox.DispatchAll(ctx, []event.Event{unknown})
	})
	require.Error(t, err)
	require.Empty(t, relay.Store.Records())
}
