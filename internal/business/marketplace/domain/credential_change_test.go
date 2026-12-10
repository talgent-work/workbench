package domain_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/stretchr/testify/require"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
	"github.com/talgent-work/workbench/internal/testsupport/eventtest"
)

func changes(auth *domain.ProviderAuthorization) []domain.CredentialChange {
	var recorded []domain.CredentialChange
	for _, event := range auth.Events() {
		changed := event.(domain.CredentialChanged)
		recorded = append(recorded, changed.Change)
	}
	return recorded
}

// Every change consumers must act on is recorded once, naming only the
// authorization and the kind of change.
func TestCredentialChangesAreRecordedForConsumers(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	renewed := domain.CredentialSet{AccessTokenCiphertext: "renewed", RefreshTokenCiphertext: "refresh", ExpiresAt: now.Add(8 * time.Hour), RefreshTokenExpiresAt: now.Add(24 * time.Hour)}
	renewing := authorizationAuthority{renew: func(domain.CredentialSet) (domain.CredentialRenewal, error) {
		return domain.CredentialRenewal{Credentials: renewed}, nil
	}, revoke: func(domain.CredentialSet) (bool, error) { return true, nil }}

	auth := providerAuthorizationForTest(t, now.Add(time.Minute))
	require.Empty(t, changes(auth), "a new authorization has no consumers to tell")
	require.NoError(t, auth.RenewCredentials(ctx, now, 5*time.Minute, false, renewing))
	recorded := auth.Events()
	require.Equal(t, []domainevent.Event{domain.CredentialChanged{AuthorizationID: auth.ID, Change: domain.CredentialRenewed}}, eventtest.Named(t, recorded[:1]))
	require.Equal(t, now, recorded[0].(domain.CredentialChanged).OccurredAt)
	require.Empty(t, auth.Events(), "draining empties the record")
	require.NoError(t, auth.RenewCredentials(ctx, now, 5*time.Minute, false, renewing))
	require.Empty(t, changes(auth), "a credential still valid is not renewed again")

	require.NoError(t, auth.ReplaceWith(domain.ProviderAuthorizationInput{OwnerID: auth.OwnerID, Provider: auth.Provider, ProviderAccountID: "123", ProviderLogin: "octocat", AccessTokenCiphertext: "again", RefreshTokenCiphertext: "refresh"}))
	require.Equal(t, []domain.CredentialChange{domain.CredentialReauthorized}, changes(auth))

	require.NoError(t, auth.CancelAuthorization(ctx, auth.OwnerID, now, renewing))
	require.Equal(t, []domain.CredentialChange{domain.CredentialRevoked}, changes(auth))
	require.NoError(t, auth.MarkRevoked(now))
	require.Empty(t, changes(auth), "accepting a revocation again records nothing")
}

func TestUnrenewableCredentialRecordsReconnectRequired(t *testing.T) {
	now := time.Now().UTC()
	auth := providerAuthorizationForTest(t, now.Add(-time.Minute))
	refused := authorizationAuthority{renew: func(domain.CredentialSet) (domain.CredentialRenewal, error) {
		return domain.CredentialRenewal{ReconnectRequired: true}, nil
	}}
	require.ErrorIs(t, auth.RenewCredentials(context.Background(), now, 0, false, refused), domain.ErrAuthorizationReconnectRequired)
	require.Equal(t, []domain.CredentialChange{domain.CredentialReconnectRequired}, changes(auth))

	// A temporary failure is not a change consumers must act on.
	auth = providerAuthorizationForTest(t, now.Add(-time.Minute))
	unavailable := authorizationAuthority{renew: func(domain.CredentialSet) (domain.CredentialRenewal, error) {
		return domain.CredentialRenewal{}, errors.New("github unavailable")
	}}
	require.Error(t, auth.RenewCredentials(context.Background(), now, 0, false, unavailable))
	require.Empty(t, changes(auth))
}

// A Credential Changed an Outbox record of the earlier release stores, where
// event_id and occurred_at came from an embedded value, decodes with the same
// EventID and OccurredAt and encodes back under the same names.
func TestAStoredCredentialChangedKeepsItsEventIDAndTime(t *testing.T) {
	stored := `{"event_id":"0193b4c2-7d10-7a3e-9f00-1a2b3c4d5e6f","occurred_at":"2026-12-08T01:00:00Z","authorization_id":"auth-1","change":"renewed"}`

	var changed domain.CredentialChanged
	require.NoError(t, json.Unmarshal([]byte(stored), &changed))
	require.Equal(t, domain.CredentialChanged{
		EventID: "0193b4c2-7d10-7a3e-9f00-1a2b3c4d5e6f", OccurredAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
		AuthorizationID: "auth-1", Change: domain.CredentialRenewed,
	}, changed)
	encoded, err := json.Marshal(changed)
	require.NoError(t, err)
	require.JSONEq(t, stored, string(encoded))
}
