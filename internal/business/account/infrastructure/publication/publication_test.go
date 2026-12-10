package publication_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	accountintegrationv1 "github.com/talgent-work/contracts/gen/go/account/integration/v1"
	"github.com/talgent-work/workbench/internal/business/account/domain"
	"github.com/talgent-work/workbench/internal/business/account/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/testsupport/publicationtest"
)

// A removal is published as Application Removed, keyed by its Application,
// under the event's identity and time, so every retry is the same message.
func TestApplicationRemovedIsPublishedFromTheRemoval(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	at := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	application, _, err := domain.RegisterApplication(domain.AccountID("0190a0b2-0000-7000-8000-000000000001"), "Support Desk", at)
	require.NoError(t, err)
	require.NoError(t, application.Remove(application.ApplicationOwner, at.Add(time.Minute)))
	removed := application.Events.Drain()[0].(domain.ApplicationRemovedEvent)

	msg := relay.Publish(t, publication.ApplicationRemoved, removed)
	relay.PublishTwice(t, publication.ApplicationRemoved, removed)

	id := string(application.ID)
	require.Equal(t, id, msg.Key())
	require.Equal(t, at.Add(time.Minute), msg.OccurredAt())
	require.NotEmpty(t, msg.ID(), "the message ID is the event's Delivery key")
	payload, ok := msg.Payload().(*accountintegrationv1.ApplicationRemovedV1)
	require.True(t, ok)
	require.Equal(t, id, payload.GetApplicationId())
	require.Equal(t, removed.EventID, payload.GetEventId())
	require.Equal(t, at.Add(time.Minute), payload.GetOccurredAt().AsTime())
	require.Equal(t, []string{publication.ApplicationRemoved}, relay.Handlers(), "every message Account publishes is bound")
}
