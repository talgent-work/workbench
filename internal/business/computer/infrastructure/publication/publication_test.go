package publication_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	"github.com/talgent-work/workbench/internal/business/computer/domain"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/testsupport/publicationtest"
)

var at = time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC)

// laptop is a registered Managed Computer, unreachable until it connects.
func laptop(t *testing.T) *domain.Computer {
	t.Helper()
	computer, err := domain.Register(domain.Registration{ComputerID: uuid.NewString(), OwnerID: "person", Name: "Laptop", Now: at,
		Credential: domain.Credential{Digest: domain.DigestCredential("secret"), ExpiresAt: at.Add(time.Hour)}})
	require.NoError(t, err)
	return computer
}

func only[E domain.Event](t *testing.T, events []domain.Event) E {
	t.Helper()
	require.Len(t, events, 1)
	event, ok := events[0].(E)
	require.True(t, ok)
	return event
}

// A waiting Desk seated is published as Desk Assigned, keyed by its Work,
// with the time it was seated.
func TestDeskSeatedIsPublishedAsDeskAssigned(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	computer := laptop(t)
	require.NoError(t, computer.RegainReach(at))
	require.NoError(t, computer.ReportVersions(domain.ReportedVersions{TalgentComputer: "1.0.0"}))
	require.NoError(t, computer.SetRoomRules(domain.Room{Desks: 1}, domain.AdmissionQueue, at))
	run := func() domain.RunAdmission {
		return domain.RunAdmission{DeskID: uuid.NewString(), WorkID: uuid.NewString(), WorkOwnerID: "person", StarterID: "person", Demand: domain.Room{Desks: 1}, Now: at}
	}
	_, _, err := computer.AdmitRun(run())
	require.NoError(t, err)
	waiting, _, err := computer.AdmitRun(run())
	require.NoError(t, err)
	waiting.Events.Drain()
	seatedAt := at.Add(time.Minute)
	require.NoError(t, waiting.TakeSeat(seatedAt))
	seated := only[domain.DeskSeated](t, waiting.Events.Drain())

	msg := relay.Publish(t, publication.DeskAssigned, seated)
	relay.PublishTwice(t, publication.DeskAssigned, seated)

	require.Equal(t, waiting.WorkID, msg.Key())
	require.Equal(t, seatedAt, msg.OccurredAt())
	payload, ok := msg.Payload().(*computerintegrationv1.DeskAssignedV1)
	require.True(t, ok)
	require.Equal(t, seated.EventID, payload.GetEventId())
	require.Equal(t, seatedAt, payload.GetOccurredAt().AsTime())
	require.Equal(t, computer.ID, payload.GetComputerId())
	require.Equal(t, waiting.ID, payload.GetDeskId())
	require.Equal(t, waiting.WorkID, payload.GetWorkId())
}

// Presence changes are published keyed by the Computer, a loss carrying since
// when reach was lost.
func TestPresenceChangesArePublishedKeyedByTheComputer(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	computer := laptop(t)
	regained := at.Add(time.Minute)
	require.NoError(t, computer.RegainReach(regained))
	reachable := only[domain.ComputerBecameReachable](t, computer.Events.Drain())
	lost, recordedAt := at.Add(2*time.Minute), at.Add(3*time.Minute)
	require.NoError(t, computer.LoseReach(lost, recordedAt))
	unreachable := only[domain.ComputerBecameUnreachable](t, computer.Events.Drain())

	msg := relay.Publish(t, publication.ComputerBecameReachable, reachable)
	relay.PublishTwice(t, publication.ComputerBecameReachable, reachable)
	require.Equal(t, computer.ID, msg.Key())
	require.Equal(t, regained, msg.OccurredAt())
	back, ok := msg.Payload().(*computerintegrationv1.ComputerBecameReachableV1)
	require.True(t, ok)
	require.Equal(t, reachable.EventID, back.GetEventId())
	require.Equal(t, computer.ID, back.GetComputerId())
	require.Equal(t, regained, back.GetOccurredAt().AsTime())

	msg = relay.Publish(t, publication.ComputerBecameUnreachable, unreachable)
	relay.PublishTwice(t, publication.ComputerBecameUnreachable, unreachable)
	require.Equal(t, computer.ID, msg.Key())
	away, ok := msg.Payload().(*computerintegrationv1.ComputerBecameUnreachableV1)
	require.True(t, ok)
	require.Equal(t, unreachable.EventID, away.GetEventId())
	require.Equal(t, computer.ID, away.GetComputerId())
	require.Equal(t, lost, away.GetSince().AsTime())
	require.Equal(t, recordedAt, away.GetOccurredAt().AsTime())
}

// A removal is published as Computer Removed, keyed by the Computer, with the
// time it was removed.
func TestComputerRemovedIsPublishedKeyedByTheComputer(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	computer := laptop(t)
	removedAt := at.Add(time.Hour)
	require.NoError(t, computer.Remove(removedAt))
	removed := only[domain.ComputerRemoved](t, computer.Events.Drain())

	msg := relay.Publish(t, publication.ComputerRemoved, removed)
	relay.PublishTwice(t, publication.ComputerRemoved, removed)

	require.Equal(t, computer.ID, msg.Key())
	payload, ok := msg.Payload().(*computerintegrationv1.ComputerRemovedV1)
	require.True(t, ok)
	require.Equal(t, removed.EventID, payload.GetEventId())
	require.Equal(t, computer.ID, payload.GetComputerId())
	require.Equal(t, removedAt, payload.GetOccurredAt().AsTime())
}

// Every message Computer publishes is bound, each under its own name; the
// events nothing publishes leave no record.
func TestEveryMessageComputerPublishesIsBound(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	computer := laptop(t)
	desk := uuid.NewString()
	relay.Commit(t,
		domain.DeskSeated{Occurrence: domain.Occurrence{EventID: uuid.NewString(), OccurredAt: at}, DeskID: desk, ComputerID: computer.ID, WorkID: "work"},
		domain.ComputerBecameReachable{Occurrence: domain.Occurrence{EventID: uuid.NewString(), OccurredAt: at}, ComputerID: computer.ID},
		domain.ComputerBecameUnreachable{Occurrence: domain.Occurrence{EventID: uuid.NewString(), OccurredAt: at}, ComputerID: computer.ID, Since: at},
		domain.ComputerRemoved{Occurrence: domain.Occurrence{EventID: uuid.NewString(), OccurredAt: at}, ComputerID: computer.ID},
		domain.DeskOccupied{Occurrence: domain.Occurrence{EventID: uuid.NewString(), OccurredAt: at}, DeskID: desk, WorkID: "work"},
		domain.DeskAssigned{Occurrence: domain.Occurrence{EventID: uuid.NewString(), OccurredAt: at}, ComputerID: computer.ID, DeskID: desk},
		domain.DeskVacated{Occurrence: domain.Occurrence{EventID: uuid.NewString(), OccurredAt: at}, DeskID: desk, ComputerID: computer.ID, WorkID: "work"},
	)

	require.Len(t, relay.Published.Await(t, 4), 4)
	require.Equal(t, []string{
		publication.ComputerBecameReachable, publication.ComputerBecameUnreachable, publication.ComputerRemoved, publication.DeskAssigned,
	}, relay.Handlers())
}
