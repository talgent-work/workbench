package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-jimu/components/transaction"
	"github.com/go-jimu/components/transaction/transactiontest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	"github.com/talgent-work/workbench/internal/business/computer/application"
	"github.com/talgent-work/workbench/internal/business/computer/domain"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/testsupport/publicationtest"
)

// A seating commits with the records of its events in the use case's one
// transaction, and the Relay publishes it as Desk Assigned once it commits.
func TestASeatingIsPublishedFromTheTransactionThatMadeIt(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	m := &memory{computers: map[string]domain.Computer{}, desks: map[string]domain.Desk{}}
	app := application.NewApplication(application.Dependencies{Computers: m, Desks: desks{m}, Transactions: relay.Manager, CloudCapacity: &quota{room: oneRun},
		Cloud: application.Cloud{ID: cloudID, Name: "Cloud", RunDemand: oneRun}, Events: relay.Outbox, Now: time.Now})
	require.NoError(t, app.EnsureCloud(context.Background()))
	cloud := m.computers[cloudID]
	cloud.Policy = domain.AdmissionQueue
	m.computers[cloudID] = cloud
	running, _ := admit(t, app)
	waiting, admission := admit(t, app)
	require.Equal(t, application.AnswerWaiting, admission.Answer)
	require.Empty(t, relay.Published.Messages(), "nothing Computer publishes happened yet")

	require.NoError(t, app.LeaveDesk(context.Background(), running))

	messages := relay.Published.Await(t, 1)
	require.Len(t, messages, 1)
	assigned, ok := messages[0].Payload().(*computerintegrationv1.DeskAssignedV1)
	require.True(t, ok)
	seated := m.desks[waiting]
	require.Equal(t, seated.WorkID, messages[0].Key())
	require.Equal(t, waiting, assigned.GetDeskId())
	require.Equal(t, seated.Since, assigned.GetOccurredAt().AsTime())
	require.Equal(t, []string{publication.DeskAssigned}, relay.Handlers())
}

// A use case whose events cannot be recorded fails, and its transaction
// rolls back with them: nothing it changed commits.
func TestAChangeRollsBackWhenItsEventsAreNotRecorded(t *testing.T) {
	driver := &transactiontest.Driver{}
	manager, err := transaction.NewManager(driver)
	require.NoError(t, err)
	m := &memory{computers: map[string]domain.Computer{}, desks: map[string]domain.Desk{}}
	app := application.NewApplication(application.Dependencies{Computers: m, Desks: desks{m}, Transactions: manager, CloudCapacity: &quota{room: oneRun},
		Cloud: application.Cloud{ID: cloudID, Name: "Cloud", RunDemand: oneRun}, Events: unrecorded{}, Now: time.Now})
	m.computers[cloudID] = domain.Computer{ID: cloudID, Kind: domain.KindCloud, Name: "Cloud", Capacity: oneRun, Policy: domain.AdmissionReject,
		Presence: domain.Presence{Reachable: true}, State: domain.StateActive}

	_, err = app.AdmitRun(context.Background(), application.AdmitRun{ComputerID: cloudID, DeskID: uuid.NewString(), WorkID: uuid.NewString(), WorkOwnerID: "owner", StarterID: "owner"})
	require.ErrorIs(t, err, errUnrecorded)
	require.Equal(t, transactiontest.RolledBack, driver.Last().State(), "the admission's transaction rolls back")
}

var errUnrecorded = errors.New("events not recorded")

// unrecorded is an Outbox that cannot record events.
type unrecorded struct{}

func (unrecorded) Dispatch(context.Context, domain.Event) error      { return errUnrecorded }
func (unrecorded) DispatchAll(context.Context, []domain.Event) error { return errUnrecorded }
