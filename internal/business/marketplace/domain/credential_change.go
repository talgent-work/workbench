package domain

import (
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/samber/oops"
)

// CredentialChange names how the credential of a Provider Authorization
// changed for its consumers.
type CredentialChange string

const (
	CredentialRenewed           CredentialChange = "renewed"
	CredentialReauthorized      CredentialChange = "reauthorized"
	CredentialRevoked           CredentialChange = "revoked"
	CredentialReconnectRequired CredentialChange = "reconnect_required"
)

const EventKindCredentialChanged domainevent.Kind = "marketplace.credential.changed"

// CredentialChanged records that consumers of the authorization must obtain
// its current credentials again. It carries no credential material.
type CredentialChanged struct {
	EventID         string           `json:"event_id"`
	OccurredAt      time.Time        `json:"occurred_at"`
	AuthorizationID string           `json:"authorization_id"`
	Change          CredentialChange `json:"change"`
}

func (CredentialChanged) Kind() domainevent.Kind { return EventKindCredentialChanged }

// Validate admits a change that names its authorization and one of the
// changes consumers act on.
func (e CredentialChanged) Validate() error {
	switch e.Change {
	case CredentialRenewed, CredentialReauthorized, CredentialRevoked, CredentialReconnectRequired:
	default:
		return oops.Errorf("marketplace: unknown credential change %q", e.Change)
	}
	if e.AuthorizationID == "" {
		return oops.New("marketplace: a credential change names its authorization")
	}
	return nil
}
func (e CredentialChanged) Key() string { return e.AuthorizationID }

// Events drains the domain events the authorization recorded since it was
// loaded; the caller dispatches them once the authorization is saved.
func (a *ProviderAuthorization) Events() []domainevent.Event {
	if a.events == nil {
		return nil
	}
	events := a.events.Drain()
	a.events = nil
	return events
}

func (a *ProviderAuthorization) recordCredentialChange(change CredentialChange, now time.Time) {
	if a.events == nil {
		a.events = domainevent.NewCollection()
	}
	a.events.Add(CredentialChanged{EventID: newEventID(), OccurredAt: now.UTC(), AuthorizationID: a.ID, Change: change})
}
