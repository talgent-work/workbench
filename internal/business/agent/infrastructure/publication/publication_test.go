package publication_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agentintegrationv1 "github.com/talgent-work/contracts/gen/go/agent/integration/v1"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/testsupport/publicationtest"
)

// A settlement is published as Platform Input Settled, keyed by its Work,
// under the event's identity and time, so every retry is the same message.
func TestASettlementIsPublishedAsPlatformInputSettled(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	for outcome, want := range map[domain.InputOutcome]agentintegrationv1.PlatformInputOutcome{
		domain.InputCompleted: agentintegrationv1.PlatformInputOutcome_PLATFORM_INPUT_OUTCOME_COMPLETED,
		domain.InputAbandoned: agentintegrationv1.PlatformInputOutcome_PLATFORM_INPUT_OUTCOME_ABANDONED,
		domain.InputDropped:   agentintegrationv1.PlatformInputOutcome_PLATFORM_INPUT_OUTCOME_DROPPED,
	} {
		settled, err := domain.SettleInput("work-1", "input-"+string(outcome), outcome, at)
		require.NoError(t, err)

		msg := relay.Publish(t, publication.PlatformInputSettled, settled)
		relay.PublishTwice(t, publication.PlatformInputSettled, settled)

		require.Equal(t, "work-1", msg.Key())
		require.Equal(t, at, msg.OccurredAt())
		payload, ok := msg.Payload().(*agentintegrationv1.PlatformInputSettledV1)
		require.True(t, ok)
		require.Equal(t, settled.EventID, payload.GetEventId())
		require.Equal(t, at, payload.GetOccurredAt().AsTime())
		require.Equal(t, "work-1", payload.GetWorkId())
		require.Equal(t, settled.InputID, payload.GetInputId())
		require.Equal(t, want, payload.GetOutcome())
	}
	require.Equal(t, []string{publication.PlatformInputSettled}, relay.Handlers(), "every message Agent publishes is bound")
}
