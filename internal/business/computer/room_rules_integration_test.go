//go:build integration

package computer_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	computerprivatev1 "github.com/talgent-work/contracts/gen/go/computer/private/v1"
	computerpublicv1 "github.com/talgent-work/contracts/gen/go/computer/public/v1"
)

// registerOnline registers a machine for person and connects it.
func registerOnline(t *testing.T, c clients) string {
	t.Helper()
	ctx := context.Background()
	started, err := c.registration.StartRegistration(ctx, &computerpublicv1.StartRegistrationRequest{MachineName: "laptop"})
	require.NoError(t, err)
	_, err = c.computers.ApproveRegistration(as(ctx, person), &computerpublicv1.ApproveRegistrationRequest{UserCode: started.GetUserCode()})
	require.NoError(t, err)
	redeemed, err := c.registration.RedeemRegistration(ctx, &computerpublicv1.RedeemRegistrationRequest{DeviceCode: started.GetDeviceCode()})
	require.NoError(t, err)
	_, err = c.connections.ReportReachable(ctx, &computerprivatev1.ReportReachableRequest{ComputerId: redeemed.GetComputerId(), Versions: &computerprivatev1.ReportedVersions{TalgentComputer: "0.1.0"}})
	require.NoError(t, err)
	return redeemed.GetComputerId()
}

func admitRun(t *testing.T, c clients, computerID string) (string, *computerprivatev1.AdmitRunResponse) {
	t.Helper()
	desk := uuid.NewString()
	answer, err := c.admission.AdmitRun(context.Background(), &computerprivatev1.AdmitRunRequest{ComputerId: computerID, DeskId: desk, WorkId: uuid.NewString(), WorkOwnerId: person, StarterId: person})
	require.NoError(t, err)
	return desk, answer
}

func deskState(t *testing.T, c clients, desk string) computerprivatev1.DeskState {
	t.Helper()
	return getDesk(t, c, desk).GetState()
}

func getDesk(t *testing.T, c clients, desk string) *computerprivatev1.GetDeskResponse {
	t.Helper()
	got, err := c.admission.GetDesk(context.Background(), &computerprivatev1.GetDeskRequest{DeskId: desk})
	require.NoError(t, err)
	return got
}

// Its owner sets a Managed Computer's Capacity and Admission Policy; a full
// queueing Computer queues a run and seats it when a Desk leaves.
func TestAnOwnerSetsRoomRulesThatAdmissionRespects(t *testing.T) {
	c := start(t)
	ctx := context.Background()
	computerID := registerOnline(t, c)
	listed, err := c.computers.ListComputers(as(ctx, person), &computerpublicv1.ListComputersRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, listed.GetComputers()[0].GetCapacity(), "a new Managed Computer runs one Work at once")
	require.Equal(t, computerpublicv1.AdmissionPolicy_ADMISSION_POLICY_REJECT, listed.GetComputers()[0].GetAdmissionPolicy())

	running, seated := admitRun(t, c, computerID)
	require.Equal(t, computerprivatev1.AdmissionAnswer_ADMISSION_ANSWER_SEATED, seated.GetAnswer())
	_, rejected := admitRun(t, c, computerID)
	require.Equal(t, computerprivatev1.AdmissionAnswer_ADMISSION_ANSWER_REJECTED, rejected.GetAnswer())
	require.Equal(t, computerprivatev1.RejectionReason_REJECTION_REASON_FULL, rejected.GetReason())

	_, err = c.computers.SetRoomRules(as(ctx, other), &computerpublicv1.SetRoomRulesRequest{ComputerId: computerID, Capacity: 1, AdmissionPolicy: computerpublicv1.AdmissionPolicy_ADMISSION_POLICY_QUEUE})
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "another person's Computer is not found")
	_, err = c.computers.SetRoomRules(as(ctx, person), &computerpublicv1.SetRoomRulesRequest{ComputerId: computerID, Capacity: 0, AdmissionPolicy: computerpublicv1.AdmissionPolicy_ADMISSION_POLICY_QUEUE})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = c.computers.SetRoomRules(as(ctx, person), &computerpublicv1.SetRoomRulesRequest{ComputerId: computerID, Capacity: 1})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a policy is required")
	set, err := c.computers.SetRoomRules(as(ctx, person), &computerpublicv1.SetRoomRulesRequest{ComputerId: computerID, Capacity: 1, AdmissionPolicy: computerpublicv1.AdmissionPolicy_ADMISSION_POLICY_QUEUE})
	require.NoError(t, err)
	require.Equal(t, computerpublicv1.AdmissionPolicy_ADMISSION_POLICY_QUEUE, set.GetComputer().GetAdmissionPolicy())
	require.EqualValues(t, 1, set.GetComputer().GetRunning())

	waiting, queued := admitRun(t, c, computerID)
	require.Equal(t, computerprivatev1.AdmissionAnswer_ADMISSION_ANSWER_WAITING, queued.GetAnswer())
	require.Nil(t, getDesk(t, c, waiting).GetSeatedAt(), "a waiting Desk was not seated")
	require.Equal(t, computerprivatev1.DeskState_DESK_STATE_WAITING, deskState(t, c, waiting))
	listed, err = c.computers.ListComputers(as(ctx, person), &computerpublicv1.ListComputersRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, listed.GetComputers()[0].GetWaiting())

	beforeSeating := time.Now().Add(-time.Second)
	_, err = c.admission.LeaveDesk(ctx, &computerprivatev1.LeaveDeskRequest{DeskId: running})
	require.NoError(t, err)
	seatedDesk := getDesk(t, c, waiting)
	require.Equal(t, computerprivatev1.DeskState_DESK_STATE_OCCUPIED, seatedDesk.GetState(), "the room the Desk freed seats the head of the line")
	require.True(t, seatedDesk.GetSeatedAt().AsTime().After(beforeSeating), "a seated Desk says when it was seated")
	assigned := publishedOf[*computerintegrationv1.DeskAssignedV1](c.published.Await(t, 2))
	require.Len(t, assigned, 1, "the seating is published as Desk Assigned")
	require.Equal(t, waiting, assigned[0].GetDeskId())
	require.Equal(t, computerID, assigned[0].GetComputerId())
	require.WithinDuration(t, seatedDesk.GetSeatedAt().AsTime(), assigned[0].GetOccurredAt().AsTime(), time.Millisecond, "with the time it was seated, which the Desk stores to the millisecond")
	require.Equal(t, computerprivatev1.DeskState_DESK_STATE_VACATED, deskState(t, c, running))
	_, err = c.admission.GetDesk(ctx, &computerprivatev1.GetDeskRequest{DeskId: uuid.NewString()})
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// A withdrawn waiting run gives up its place without freeing room.
	withdrawn, _ := admitRun(t, c, computerID)
	_, err = c.admission.LeaveDesk(ctx, &computerprivatev1.LeaveDeskRequest{DeskId: withdrawn})
	require.NoError(t, err)
	listed, err = c.computers.ListComputers(as(ctx, person), &computerpublicv1.ListComputersRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, listed.GetComputers()[0].GetRunning())
	require.Zero(t, listed.GetComputers()[0].GetWaiting())
	_, err = c.computers.SetRoomRules(as(ctx, person), &computerpublicv1.SetRoomRulesRequest{ComputerId: computerID, Capacity: 1, AdmissionPolicy: computerpublicv1.AdmissionPolicy_ADMISSION_POLICY_REJECT})
	require.NoError(t, err)
}
