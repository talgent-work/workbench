// Package publication is every Integration Message Marketplace publishes:
// each is bound to Marketplace's Outbox under a stable name, so its Relay
// publishes the message until the broker accepts it. A translation is a
// plain function of the event: the event's EventID is the fact it publishes
// (publish.Outgoing.FactID), from which the message ID is derived, and the
// payload's event_id, and its times are the event's, so every retry, and
// every dispatch of the same fact, publishes the same message, which a
// consumer's Inbox applies once.
package publication

import (
	"errors"

	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/event/outbox/publish"
	"github.com/go-jimu/components/message"
	"google.golang.org/protobuf/types/known/timestamppb"

	marketplaceintegrationv1 "github.com/talgent-work/contracts/gen/go/marketplace/integration/v1"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// CredentialChanged names the binding that publishes Credential Changed.
// Names key the Outbox records, so they never change.
const CredentialChanged = "marketplace.publish-credential-changed"

// Bind binds every message Marketplace publishes to its Outbox.
func Bind(ob *outbox.Outbox, pub message.Publisher) error {
	return errors.Join(
		publish.Bind(ob, CredentialChanged, pub, TranslateCredentialChanged),
	)
}

// TranslateCredentialChanged publishes a credential change as Credential
// Changed, keyed by the authorization so one authorization's changes stay in
// order. It names the authorization and the change, never credentials.
// CredentialChanged.Validate admits only the changes listed here, at
// dispatch and on every read of the stored event.
func TranslateCredentialChanged(changed domain.CredentialChanged) publish.Outgoing {
	return publish.Outgoing{
		FactID: changed.EventID,
		Payload: &marketplaceintegrationv1.CredentialChangedV1{
			EventId: changed.EventID, OccurredAt: timestamppb.New(changed.OccurredAt),
			AuthorizationId: changed.AuthorizationID, Change: changes[changed.Change],
		},
		Key:        changed.AuthorizationID,
		OccurredAt: changed.OccurredAt,
	}
}

var changes = map[domain.CredentialChange]marketplaceintegrationv1.CredentialChange{
	domain.CredentialRenewed:           marketplaceintegrationv1.CredentialChange_CREDENTIAL_CHANGE_RENEWED,
	domain.CredentialReauthorized:      marketplaceintegrationv1.CredentialChange_CREDENTIAL_CHANGE_REAUTHORIZED,
	domain.CredentialRevoked:           marketplaceintegrationv1.CredentialChange_CREDENTIAL_CHANGE_REVOKED,
	domain.CredentialReconnectRequired: marketplaceintegrationv1.CredentialChange_CREDENTIAL_CHANGE_RECONNECT_REQUIRED,
}

// Changes is every change Marketplace publishes, with the contract's value
// for it.
func Changes() map[domain.CredentialChange]marketplaceintegrationv1.CredentialChange {
	copied := make(map[domain.CredentialChange]marketplaceintegrationv1.CredentialChange, len(changes))
	for change, published := range changes {
		copied[change] = published
	}
	return copied
}
