// Package publication is every Integration Message Computer publishes: each
// is bound to Computer's Outbox under a stable name, so its Relay publishes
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

	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	"github.com/talgent-work/workbench/internal/business/computer/domain"
)

// The names of the bindings. Names key the Outbox records, so they never
// change.
const (
	DeskAssigned              = "computer.publish-desk-assigned"
	ComputerBecameReachable   = "computer.publish-computer-became-reachable"
	ComputerBecameUnreachable = "computer.publish-computer-became-unreachable"
	ComputerRemoved           = "computer.publish-computer-removed"
)

// Bind binds every message Computer publishes to its Outbox.
func Bind(ob *outbox.Outbox, pub message.Publisher) error {
	return errors.Join(
		publish.Bind(ob, DeskAssigned, pub, TranslateDeskSeated),
		publish.Bind(ob, ComputerBecameReachable, pub, TranslateComputerBecameReachable),
		publish.Bind(ob, ComputerBecameUnreachable, pub, TranslateComputerBecameUnreachable),
		publish.Bind(ob, ComputerRemoved, pub, TranslateComputerRemoved),
	)
}

// TranslateDeskSeated publishes a seated waiting Desk as Desk Assigned, keyed
// by its Work, with the time it was seated, so Agent starts the run that
// waited for it.
func TranslateDeskSeated(seated domain.DeskSeated) publish.Outgoing {
	return publish.Outgoing{
		FactID: seated.EventID,
		Payload: &computerintegrationv1.DeskAssignedV1{
			EventId: seated.EventID, OccurredAt: timestamppb.New(seated.OccurredAt),
			ComputerId: seated.ComputerID, DeskId: seated.DeskID, WorkId: seated.WorkID,
		},
		Key:        seated.WorkID,
		OccurredAt: seated.OccurredAt,
	}
}

// TranslateComputerBecameReachable publishes a regained reach as Computer
// Became Reachable, keyed by the Computer.
func TranslateComputerBecameReachable(reachable domain.ComputerBecameReachable) publish.Outgoing {
	return publish.Outgoing{
		FactID: reachable.EventID,
		Payload: &computerintegrationv1.ComputerBecameReachableV1{
			EventId: reachable.EventID, OccurredAt: timestamppb.New(reachable.OccurredAt), ComputerId: reachable.ComputerID,
		},
		Key:        reachable.ComputerID,
		OccurredAt: reachable.OccurredAt,
	}
}

// TranslateComputerBecameUnreachable publishes a lost reach as Computer
// Became Unreachable, keyed by the Computer, carrying since when reach was
// lost.
func TranslateComputerBecameUnreachable(unreachable domain.ComputerBecameUnreachable) publish.Outgoing {
	return publish.Outgoing{
		FactID: unreachable.EventID,
		Payload: &computerintegrationv1.ComputerBecameUnreachableV1{
			EventId: unreachable.EventID, OccurredAt: timestamppb.New(unreachable.OccurredAt),
			ComputerId: unreachable.ComputerID, Since: timestamppb.New(unreachable.Since),
		},
		Key:        unreachable.ComputerID,
		OccurredAt: unreachable.OccurredAt,
	}
}

// TranslateComputerRemoved publishes a removal as Computer Removed, keyed by
// the Computer.
func TranslateComputerRemoved(removed domain.ComputerRemoved) publish.Outgoing {
	return publish.Outgoing{
		FactID: removed.EventID,
		Payload: &computerintegrationv1.ComputerRemovedV1{
			EventId: removed.EventID, OccurredAt: timestamppb.New(removed.OccurredAt), ComputerId: removed.ComputerID,
		},
		Key:        removed.ComputerID,
		OccurredAt: removed.OccurredAt,
	}
}
