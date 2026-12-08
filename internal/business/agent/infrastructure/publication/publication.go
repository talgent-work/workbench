// Package publication is every Integration Message Agent publishes: each is
// bound to Agent's Outbox under a stable name, so its Relay publishes the
// message until the broker accepts it. A translation is a plain function of
// the event: the event's EventID is the fact it publishes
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

	agentintegrationv1 "github.com/talgent-work/contracts/gen/go/agent/integration/v1"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// PlatformInputSettled names the binding that publishes Platform Input
// Settled. Names key the Outbox records, so they never change.
const PlatformInputSettled = "agent.publish-platform-input-settled"

// Bind binds every message Agent publishes to its Outbox.
func Bind(ob *outbox.Outbox, pub message.Publisher) error {
	return errors.Join(
		publish.Bind(ob, PlatformInputSettled, pub, TranslateInputSettled),
	)
}

var inputOutcomes = map[domain.InputOutcome]agentintegrationv1.PlatformInputOutcome{
	domain.InputCompleted: agentintegrationv1.PlatformInputOutcome_PLATFORM_INPUT_OUTCOME_COMPLETED,
	domain.InputAbandoned: agentintegrationv1.PlatformInputOutcome_PLATFORM_INPUT_OUTCOME_ABANDONED,
	domain.InputDropped:   agentintegrationv1.PlatformInputOutcome_PLATFORM_INPUT_OUTCOME_DROPPED,
}

// TranslateInputSettled publishes a settlement as Platform Input Settled,
// keyed by the Work, so one Work's settlements stay in order. Validate
// refuses an unknown outcome before it is recorded, and again on decoding a
// stored one, so every settlement here maps.
func TranslateInputSettled(settled domain.InputSettled) publish.Outgoing {
	return publish.Outgoing{
		FactID: settled.EventID,
		Payload: &agentintegrationv1.PlatformInputSettledV1{
			EventId: settled.EventID, OccurredAt: timestamppb.New(settled.OccurredAt),
			WorkId: settled.WorkID, InputId: settled.InputID, Outcome: inputOutcomes[settled.Outcome],
		},
		Key:        settled.WorkID,
		OccurredAt: settled.OccurredAt,
	}
}
