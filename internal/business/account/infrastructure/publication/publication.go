// Package publication is every Integration Message Account publishes: each
// is bound to Account's Outbox under a stable name, so its Relay publishes
// the message until the broker accepts it. A translation is a plain function
// of the event: the event's EventID is the fact it publishes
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

	accountintegrationv1 "github.com/talgent-work/contracts/gen/go/account/integration/v1"
	"github.com/talgent-work/workbench/internal/business/account/domain"
)

// ApplicationRemoved names the binding that publishes Application Removed.
// Names key the Outbox records, so they never change.
const ApplicationRemoved = "account.publish-application-removed"

// Bind binds every message Account publishes to its Outbox.
func Bind(ob *outbox.Outbox, pub message.Publisher) error {
	return errors.Join(
		publish.Bind(ob, ApplicationRemoved, pub, TranslateApplicationRemoved),
	)
}

// TranslateApplicationRemoved publishes a removal as Application Removed,
// keyed by the Application, so Agent closes its Works.
func TranslateApplicationRemoved(removed domain.ApplicationRemovedEvent) publish.Outgoing {
	id := string(removed.ApplicationID)
	return publish.Outgoing{
		FactID: removed.EventID,
		Payload: &accountintegrationv1.ApplicationRemovedV1{
			EventId: removed.EventID, OccurredAt: timestamppb.New(removed.OccurredAt), ApplicationId: id,
		},
		Key:        id,
		OccurredAt: removed.OccurredAt,
	}
}
