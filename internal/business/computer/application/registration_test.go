package application_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/computer/application"
	"github.com/talgent-work/workbench/internal/business/computer/domain"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure"
	"github.com/talgent-work/workbench/internal/business/computer/infrastructure/registration"
	"github.com/talgent-work/workbench/internal/testsupport/eventtest"
)

type managedFixture struct {
	app    *application.Application
	memory *memory
	redis  *miniredis.Miniredis
	events *dispatched
	now    time.Time
}

func newManaged(t *testing.T) *managedFixture {
	t.Helper()
	server := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	f := &managedFixture{memory: &memory{computers: map[string]domain.Computer{}, desks: map[string]domain.Desk{}}, redis: server, events: &dispatched{}, now: time.Now().UTC()}
	f.app = application.NewApplication(application.Dependencies{Computers: f.memory, Desks: desks{f.memory}, Transactions: inline{}, CloudCapacity: &quota{room: oneRun}, Queries: queries{f.memory},
		Registrations: registration.NewStore(rdb), Connections: infrastructure.NewGatewayConnections(rdb), Events: f.events, Now: func() time.Time { return f.now }})
	return f
}

// connectionTTL is how long the Gateway's record outlives its connection's
// last heartbeat.
const connectionTTL = 90 * time.Second

// connect records, as the Computer Gateway does, that a connection of the
// Computer is held now.
func (f *managedFixture) connect(id string) {
	key := "computer:connection:" + id
	f.redis.HSet(key, "connection_id", "conn-1", "replica", "a")
	f.redis.SetTTL(key, connectionTTL)
}

// disconnect forgets the Computer's connection record, as the Gateway does
// when the connection closes.
func (f *managedFixture) disconnect(id string) { f.redis.Del("computer:connection:" + id) }

type queries struct{ *memory }

func (q queries) ListUsableComputers(context.Context, string) ([]application.UsableComputer, error) {
	return nil, nil
}
func (q queries) ListOpenDesks(context.Context, time.Time, string, int) ([]application.OpenDesk, error) {
	return nil, nil
}
func (q queries) ListManagedComputers(_ context.Context, owner string) ([]application.ManagedComputer, error) {
	var list []application.ManagedComputer
	for _, c := range q.computers {
		if c.Kind == domain.KindManaged && c.OwnerID == owner {
			list = append(list, application.ManagedComputer{ID: c.ID, Name: c.Name, Presence: c.Presence, Versions: c.Versions})
		}
	}
	return list, nil
}
func (q queries) GetManagedComputer(ctx context.Context, owner, id string) (application.ManagedComputer, error) {
	list, _ := q.ListManagedComputers(ctx, owner)
	for _, c := range list {
		if c.ID == id {
			return c, nil
		}
	}
	return application.ManagedComputer{}, domain.ErrComputerNotFound
}
func (q queries) ListManagedPresence(_ context.Context, after string, _ int) ([]application.ManagedPresence, error) {
	var page []application.ManagedPresence
	for id, c := range q.computers {
		if c.Kind == domain.KindManaged && c.State == domain.StateActive && id > after {
			page = append(page, application.ManagedPresence{ID: id, Reachable: c.Presence.Reachable})
		}
	}
	slices.SortFunc(page, func(a, b application.ManagedPresence) int { return strings.Compare(a.ID, b.ID) })
	return page, nil
}

func (f *managedFixture) register(t *testing.T, owner string) application.Redemption {
	t.Helper()
	ctx := context.Background()
	started, err := f.app.StartRegistration(ctx, "  build-box  ")
	require.NoError(t, err)
	require.Len(t, started.UserCode, 8)
	pending, err := f.app.RedeemRegistration(ctx, started.DeviceCode)
	require.NoError(t, err)
	require.True(t, pending.Pending, "nothing is registered before approval")
	typed := started.UserCode[:4] + "-" + started.UserCode[4:]
	require.NoError(t, f.app.ApproveRegistration(ctx, typed, owner))
	require.NoError(t, f.app.ApproveRegistration(ctx, started.UserCode, owner), "approving again does nothing")
	require.ErrorIs(t, f.app.ApproveRegistration(ctx, started.UserCode, "someone-else"), application.ErrRegistrationTaken)
	redeemed, err := f.app.RedeemRegistration(ctx, started.DeviceCode)
	require.NoError(t, err)
	_, err = f.app.RedeemRegistration(ctx, started.DeviceCode)
	require.ErrorIs(t, err, application.ErrRegistrationNotFound, "the credential is issued once")
	return redeemed
}

func TestApprovedRegistrationRegistersAManagedComputerForItsApprover(t *testing.T) {
	f := newManaged(t)
	redeemed := f.register(t, "person")
	computer := f.memory.computers[redeemed.ComputerID]
	require.Equal(t, domain.KindManaged, computer.Kind)
	require.Equal(t, "person", computer.OwnerID)
	require.Equal(t, "build-box", computer.Name)
	require.False(t, computer.Presence.Reachable)
	require.NotContains(t, computer.Credential.Digest, redeemed.Credential, "only a digest is kept")
	authenticated, err := f.app.Authenticate(context.Background(), redeemed.Credential)
	require.NoError(t, err)
	require.Equal(t, application.Authenticated{ComputerID: redeemed.ComputerID}, authenticated, "a new credential is not due for rotation")
	_, err = f.app.Authenticate(context.Background(), redeemed.Credential+"x")
	require.ErrorIs(t, err, domain.ErrCredentialRejected)
	f.now = f.now.Add(application.CredentialLifetime)
	_, err = f.app.Authenticate(context.Background(), redeemed.Credential)
	require.ErrorIs(t, err, domain.ErrCredentialRejected, "an expired credential is rejected")
}

func TestEachRegistrationIsANewComputer(t *testing.T) {
	f := newManaged(t)
	first, second := f.register(t, "person"), f.register(t, "person")
	require.NotEqual(t, first.ComputerID, second.ComputerID)
}

func TestAnUnapprovedRegistrationExpires(t *testing.T) {
	f := newManaged(t)
	started, err := f.app.StartRegistration(context.Background(), "")
	require.NoError(t, err)
	f.redis.FastForward(application.RegistrationTTL + time.Second)
	_, err = f.app.RedeemRegistration(context.Background(), started.DeviceCode)
	require.ErrorIs(t, err, application.ErrRegistrationNotFound)
	require.ErrorIs(t, f.app.ApproveRegistration(context.Background(), started.UserCode, "person"), application.ErrRegistrationNotFound)
}

func TestPresenceFollowsTheComputersConnection(t *testing.T) {
	f := newManaged(t)
	ctx := context.Background()
	id := f.register(t, "person").ComputerID
	f.connect(id)
	require.NoError(t, f.app.ReportReachable(ctx, id, application.MachineReport{Versions: domain.ReportedVersions{TalgentComputer: "0.1.0"}}))
	require.True(t, f.memory.computers[id].Presence.Reachable)
	require.Equal(t, "0.1.0", f.memory.computers[id].Versions.TalgentComputer)
	reachable := dispatchedOf[domain.ComputerBecameReachable](f.events)
	require.Equal(t, []domain.ComputerBecameReachable{{ComputerID: id}}, eventtest.Named(t, reachable), "regaining reach is dispatched with its change")
	require.Equal(t, f.now, reachable[0].OccurredAt)

	require.NoError(t, f.app.ReportUnreachable(ctx, id, f.now), "a late report of an older connection is ignored while one is open")
	require.True(t, f.memory.computers[id].Presence.Reachable)
	require.NoError(t, f.app.ReportReachable(ctx, id, application.MachineReport{Versions: domain.ReportedVersions{TalgentComputer: "0.1.0"}}))
	require.Len(t, presenceChanges(f.events), 1, "an unchanged Presence dispatches nothing")

	f.disconnect(id)
	lostAt := f.now
	require.NoError(t, f.app.ReportUnreachable(ctx, id, lostAt))
	require.Equal(t, domain.Presence{UnreachableSince: lostAt}, f.memory.computers[id].Presence)
	unreachable := dispatchedOf[domain.ComputerBecameUnreachable](f.events)
	require.Equal(t, []domain.ComputerBecameUnreachable{{ComputerID: id, Since: lostAt}}, eventtest.Named(t, unreachable), "losing reach is dispatched with its time")
	require.Equal(t, f.now, unreachable[0].OccurredAt)

	// A replica that stopped abruptly leaves its record to expire; the sweep
	// records the loss.
	f.connect(id)
	require.NoError(t, f.app.ReportReachable(ctx, id, application.MachineReport{Versions: domain.ReportedVersions{TalgentComputer: "0.1.0"}}))
	lost, err := f.app.SweepPresence(ctx)
	require.NoError(t, err)
	require.Zero(t, lost)
	f.redis.FastForward(connectionTTL + time.Second)
	lost, err = f.app.SweepPresence(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, lost)
	require.False(t, f.memory.computers[id].Presence.Reachable)
	changes := presenceChanges(f.events)
	require.IsType(t, domain.ComputerBecameUnreachable{}, changes[len(changes)-1], "the sweep dispatches the loss it records")

	// A loss reported late, after the machine reconnected, is put right by
	// the next sweep.
	f.connect(id)
	regained, err := f.app.SweepPresence(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, regained)
	require.True(t, f.memory.computers[id].Presence.Reachable)
}

// presenceChanges returns the dispatched Presence changes, in order.
func presenceChanges(d *dispatched) []domain.Event {
	d.mu.Lock()
	defer d.mu.Unlock()
	var changes []domain.Event
	for _, event := range d.events {
		switch event.(type) {
		case domain.ComputerBecameReachable, domain.ComputerBecameUnreachable:
			changes = append(changes, event)
		}
	}
	return changes
}

func TestAConnectionReportsItsTalgentComputerVersion(t *testing.T) {
	f := newManaged(t)
	id := f.register(t, "person").ComputerID
	require.ErrorIs(t, f.app.ReportReachable(context.Background(), id, application.MachineReport{}), domain.ErrInvalidComputer)
}

func TestOnlyItsApproverSeesARegistrationAsTheirs(t *testing.T) {
	f := newManaged(t)
	ctx := context.Background()
	started, err := f.app.StartRegistration(ctx, "box")
	require.NoError(t, err)
	shown, err := f.app.GetRegistration(ctx, started.UserCode, "person")
	require.NoError(t, err)
	require.False(t, shown.Approved)
	require.NoError(t, f.app.ApproveRegistration(ctx, started.UserCode, "person"))
	shown, err = f.app.GetRegistration(ctx, strings.ToLower(started.UserCode), "person")
	require.NoError(t, err)
	require.True(t, shown.Approved)
	_, err = f.app.GetRegistration(ctx, started.UserCode, "other")
	require.ErrorIs(t, err, application.ErrRegistrationTaken)
}

func TestARegistrationIsNotKeptWhenRedisFails(t *testing.T) {
	f := newManaged(t)
	f.redis.Close()
	_, err := f.app.StartRegistration(context.Background(), "box")
	require.Error(t, err)
	_, err = f.app.RedeemRegistration(context.Background(), "tcd_any")
	require.Error(t, err)
	require.NotErrorIs(t, err, application.ErrRegistrationNotFound, "an outage is not an expiry")
}

func TestOnlyTheOwnerRenamesAComputer(t *testing.T) {
	f := newManaged(t)
	ctx := context.Background()
	id := f.register(t, "person").ComputerID
	renamed, err := f.app.RenameComputer(ctx, "person", id, " Studio Mac ")
	require.NoError(t, err)
	require.Equal(t, "Studio Mac", renamed.Name)
	_, err = f.app.RenameComputer(ctx, "intruder", id, "mine")
	require.ErrorIs(t, err, domain.ErrComputerNotFound)
	_, err = f.app.RenameComputer(ctx, "person", id, "  ")
	require.ErrorIs(t, err, domain.ErrInvalidComputer)
	_, err = f.app.RenameComputer(ctx, "person", cloudID, "Cloud")
	require.ErrorIs(t, err, domain.ErrComputerNotFound)
}
