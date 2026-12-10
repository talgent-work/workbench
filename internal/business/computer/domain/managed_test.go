package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/testsupport/eventtest"
)

func registered(t *testing.T, now time.Time) *Computer {
	t.Helper()
	computer, err := Register(Registration{ComputerID: uuid.NewString(), OwnerID: "person", Name: " laptop ", Now: now,
		Credential: Credential{Digest: DigestCredential("secret"), ExpiresAt: now.Add(time.Hour)}})
	require.NoError(t, err)
	return computer
}

func TestARegisteredComputerBelongsToItsApproverAndIsNotYetReachable(t *testing.T) {
	now := time.Now()
	computer := registered(t, now)
	require.Equal(t, KindManaged, computer.Kind)
	require.Equal(t, "laptop", computer.Name)
	require.Equal(t, Room{Desks: ManagedDesks}, computer.Capacity)
	require.Equal(t, Presence{UnreachableSince: now}, computer.Presence)
	require.True(t, computer.UsableBy("person", "person"))
	require.False(t, computer.UsableBy("person", "other"))

	_, err := Register(Registration{ComputerID: uuid.NewString(), OwnerID: "person", Name: "x", Now: now, Credential: Credential{Digest: "short", ExpiresAt: now.Add(time.Hour)}})
	require.ErrorIs(t, err, ErrInvalidComputer)
	_, err = Register(Registration{ComputerID: uuid.NewString(), OwnerID: "", Name: "x", Now: now, Credential: Credential{Digest: DigestCredential("s"), ExpiresAt: now.Add(time.Hour)}})
	require.ErrorIs(t, err, ErrInvalidComputer, "a Managed Computer has an owner")
}

func TestTheCredentialIsAcceptedOnlyWhileCurrent(t *testing.T) {
	now := time.Now()
	computer := registered(t, now)
	require.NoError(t, computer.Authenticate("secret", now))
	require.ErrorIs(t, computer.Authenticate("other", now), ErrCredentialRejected)
	require.ErrorIs(t, computer.Authenticate("secret", now.Add(time.Hour)), ErrCredentialRejected)
	computer.State = StateRemoved
	require.ErrorIs(t, computer.Authenticate("secret", now), ErrComputerRemoved)
}

func TestReachIsRecordedOncePerChange(t *testing.T) {
	now := time.Now()
	computer := registered(t, now)
	require.NoError(t, computer.ReportVersions(ReportedVersions{TalgentComputer: " 0.1.0 "}))
	require.Equal(t, "0.1.0", computer.Versions.TalgentComputer)
	require.NoError(t, computer.RegainReach(now))
	require.NoError(t, computer.RegainReach(now))
	lost := now.Add(time.Minute)
	recordedAt := lost.Add(time.Second)
	require.NoError(t, computer.LoseReach(lost, recordedAt))
	require.NoError(t, computer.LoseReach(lost.Add(time.Minute), recordedAt.Add(time.Minute)), "the first loss time stays")
	require.Equal(t, Presence{UnreachableSince: lost}, computer.Presence)
	events := computer.Events.Drain()
	require.Equal(t, []Event{
		ComputerBecameReachable{ComputerID: computer.ID},
		ComputerBecameUnreachable{ComputerID: computer.ID, Since: lost},
	}, eventtest.Named(t, events))
	require.Equal(t, now.UTC(), events[0].(ComputerBecameReachable).OccurredAt)
	require.Equal(t, recordedAt.UTC(), events[1].(ComputerBecameUnreachable).OccurredAt, "the loss occurred when it was recorded, since its own time")
}

func TestRenameKeepsANameWithinItsBounds(t *testing.T) {
	computer := registered(t, time.Now())
	require.NoError(t, computer.Rename(" Studio "))
	require.Equal(t, "Studio", computer.Name)
	require.ErrorIs(t, computer.Rename(strings.Repeat("x", MaxNameLength+1)), ErrInvalidComputer)
	cloud, err := NewCloud(uuid.NewString(), "Cloud", Room{Desks: 1}, AdmissionReject)
	require.NoError(t, err)
	require.ErrorIs(t, cloud.Rename("mine"), ErrInvalidComputer)
	require.ErrorIs(t, cloud.LoseReach(time.Now(), time.Now()), ErrInvalidComputer)
}

func managedRun(computer *Computer) RunAdmission {
	return RunAdmission{DeskID: uuid.NewString(), WorkID: uuid.NewString(), WorkOwnerID: computer.OwnerID, StarterID: computer.OwnerID, Demand: computer.RunDemand(Room{}), Now: time.Now()}
}

func TestItsOwnerSetsAManagedComputersDesksAndPolicy(t *testing.T) {
	now := time.Now()
	computer := registered(t, now)
	require.NoError(t, computer.RegainReach(now))
	require.NoError(t, computer.ReportVersions(ReportedVersions{TalgentComputer: "1.0.0"}))
	computer.Events.Drain()
	for _, capacity := range []Room{{}, {Desks: MaxManagedDesks + 1}, {Desks: 2, MilliCPU: 100}} {
		require.ErrorIs(t, computer.SetRoomRules(capacity, AdmissionQueue, now), ErrInvalidComputer, "a Managed Computer runs 1 to %d Works", MaxManagedDesks)
	}
	require.ErrorIs(t, computer.SetRoomRules(Room{Desks: 2}, "later", now), ErrInvalidComputer)

	require.NoError(t, computer.SetRoomRules(Room{Desks: 1}, AdmissionQueue, now))
	seated, rejection, err := computer.AdmitRun(managedRun(computer))
	require.NoError(t, err)
	require.Empty(t, rejection)
	require.Equal(t, DeskStateOccupied, seated.State)
	waiting, _, err := computer.AdmitRun(managedRun(computer))
	require.NoError(t, err)
	require.Equal(t, DeskStateWaiting, waiting.State, "a full queueing Computer queues the run")

	// Room its owner adds seats the head of the line at once.
	require.NoError(t, computer.SetRoomRules(Room{Desks: 2}, AdmissionReject, now))
	require.Empty(t, computer.WaitingLine)
	require.Equal(t, Room{Desks: 2}, computer.Occupied)
	assigned := computer.Events.Drain()
	require.Equal(t, []Event{DeskAssigned{ComputerID: computer.ID, DeskID: waiting.ID}}, eventtest.Named(t, assigned))
	require.Equal(t, now.UTC(), assigned[0].(DeskAssigned).OccurredAt, "the room was assigned when its owner added it")
	_, rejection, err = computer.AdmitRun(managedRun(computer))
	require.NoError(t, err)
	require.Equal(t, RejectedFull, rejection, "a full rejecting Computer rejects the run")
	require.ErrorIs(t, computer.SetRoomRules(Room{Desks: 1}, AdmissionReject, now), ErrCapacityBelowOccupied)

	computer.State = StateRemoved
	require.ErrorIs(t, computer.SetRoomRules(Room{Desks: 3}, AdmissionQueue, now), ErrComputerRemoved)
}

// A run asking for Claude Code's sandbox is admitted only on a machine that
// reports it can provide it, as its latest connection said.
func TestASandboxedRunNeedsAMachineThatProvidesTheSandbox(t *testing.T) {
	now := time.Now()
	computer := registered(t, now)
	require.NoError(t, computer.ReportVersions(ReportedVersions{TalgentComputer: "0.1.0"}))
	require.NoError(t, computer.RegainReach(now))
	run := RunAdmission{DeskID: uuid.NewString(), WorkID: uuid.NewString(), WorkOwnerID: "person", StarterID: "person", Demand: Room{Desks: 1}, Sandbox: true, Now: now}
	desk, rejection, err := computer.AdmitRun(run)
	require.NoError(t, err)
	require.Nil(t, desk)
	require.Equal(t, RejectedNoSandbox, rejection)

	require.NoError(t, computer.ReportSandbox(true))
	desk, rejection, err = computer.AdmitRun(run)
	require.NoError(t, err)
	require.Empty(t, rejection)
	require.NotNil(t, desk)

	cloud, err := NewCloud(uuid.NewString(), "Cloud", Room{Desks: 4}, AdmissionReject)
	require.NoError(t, err)
	require.ErrorIs(t, cloud.ReportSandbox(true), ErrInvalidComputer)
}

// A Computer Became Unreachable an Outbox record of the earlier release
// stores, where event_id and occurred_at came from an embedded value, decodes
// with the same EventID and OccurredAt and encodes back under the same names.
func TestAStoredComputerBecameUnreachableKeepsItsEventIDAndTime(t *testing.T) {
	stored := `{"event_id":"0193b4c2-7d10-7a3e-9f00-1a2b3c4d5e6f","occurred_at":"2026-12-08T01:00:00Z","computer_id":"computer-1","since":"2026-12-08T00:58:00Z"}`

	var unreachable ComputerBecameUnreachable
	require.NoError(t, json.Unmarshal([]byte(stored), &unreachable))
	require.Equal(t, ComputerBecameUnreachable{
		EventID: "0193b4c2-7d10-7a3e-9f00-1a2b3c4d5e6f", OccurredAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
		ComputerID: "computer-1", Since: time.Date(2026, 12, 8, 0, 58, 0, 0, time.UTC),
	}, unreachable)
	encoded, err := json.Marshal(unreachable)
	require.NoError(t, err)
	require.JSONEq(t, stored, string(encoded))
}
