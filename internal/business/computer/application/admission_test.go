package application_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/computer/application"
	"github.com/talgent-work/workbench/internal/business/computer/domain"
)

const cloudID = "01a19bc3-075a-7c57-b42b-7fdf73b611ed"

type memory struct {
	computers map[string]domain.Computer
	desks     map[string]domain.Desk
}

func (m *memory) Get(_ context.Context, id string) (*domain.Computer, error) {
	c, ok := m.computers[id]
	if !ok {
		return nil, domain.ErrComputerNotFound
	}
	c.Events = domain.NewEventCollection()
	return &c, nil
}

func (m *memory) Save(_ context.Context, c *domain.Computer) error {
	if stored, ok := m.computers[c.ID]; ok && stored.Version != c.Version {
		return domain.ErrConcurrentModification
	}
	saved := *c
	saved.Version++
	m.computers[c.ID] = saved
	return nil
}

func (m *memory) FindByCredential(ctx context.Context, digest string) (*domain.Computer, error) {
	for id, c := range m.computers {
		if digest != "" && (c.Credential.Digest == digest || c.PendingCredential.Digest == digest || c.RetiredCredential.Digest == digest) {
			return m.Get(ctx, id)
		}
	}
	return nil, domain.ErrComputerNotFound
}

type desks struct{ *memory }

func (d desks) Get(_ context.Context, id string) (*domain.Desk, error) {
	desk, ok := d.desks[id]
	if !ok {
		return nil, domain.ErrDeskNotFound
	}
	desk.Events = domain.NewEventCollection()
	return &desk, nil
}

func (d desks) Save(_ context.Context, desk *domain.Desk) error {
	saved := *desk
	saved.Version++
	d.desks[desk.ID] = saved
	return nil
}

func (d desks) ListOpen(_ context.Context, computerID string) ([]*domain.Desk, error) {
	var open []*domain.Desk
	for id, desk := range d.desks {
		if desk.ComputerID == computerID && desk.State != domain.DeskStateVacated {
			found, _ := d.Get(context.Background(), id)
			open = append(open, found)
		}
	}
	return open, nil
}

type inline struct{}

// dispatched records the events each use case dispatched to Computer's
// Outbox, in dispatch order.
type dispatched struct {
	mu     sync.Mutex
	events []domain.Event
}

func (d *dispatched) Dispatch(ctx context.Context, event domain.Event) error {
	return d.DispatchAll(ctx, []domain.Event{event})
}

func (d *dispatched) DispatchAll(_ context.Context, events []domain.Event) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, events...)
	return nil
}

// dispatchedOf returns the dispatched events of type E, in dispatch order.
func dispatchedOf[E domain.Event](d *dispatched) []E {
	d.mu.Lock()
	defer d.mu.Unlock()
	var of []E
	for _, event := range d.events {
		if e, ok := event.(E); ok {
			of = append(of, e)
		}
	}
	return of
}

func (inline) Within(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

// quota is the Cloud Capacity a test cluster's quota gives now.
type quota struct{ room domain.Room }

func (q *quota) Capacity(context.Context) (domain.Room, error) { return q.room, nil }

var oneRun = domain.Room{MilliCPU: 1000, MemoryBytes: 1 << 30, Desks: 1}

func newApp(t *testing.T, capacity domain.Room) (*application.Application, *memory, *quota) {
	t.Helper()
	m := &memory{computers: map[string]domain.Computer{}, desks: map[string]domain.Desk{}}
	q := &quota{room: capacity}
	app := application.NewApplication(application.Dependencies{Computers: m, Desks: desks{m}, Transactions: inline{}, CloudCapacity: q, Events: &dispatched{},
		Cloud: application.Cloud{ID: cloudID, Name: "Cloud", RunDemand: oneRun}, Now: time.Now})
	require.NoError(t, app.EnsureCloud(context.Background()))
	return app, m, q
}

func admit(t *testing.T, app *application.Application) (string, application.Admission) {
	t.Helper()
	desk := uuid.NewString()
	admission, err := app.AdmitRun(context.Background(), application.AdmitRun{ComputerID: cloudID, DeskID: desk, WorkID: uuid.NewString(), WorkOwnerID: "owner", StarterID: "owner"})
	require.NoError(t, err)
	return desk, admission
}

// The Cloud admits within the Capacity its cluster's quota gives at each
// admission: a raised quota seats more runs at once, a lowered one seats
// nothing beyond it and is taken up once enough Desks have left.
func TestCloudAdmitsWithinItsClusterQuota(t *testing.T) {
	two := domain.Room{MilliCPU: 2000, MemoryBytes: 2 << 30, Desks: 2}
	app, m, q := newApp(t, oneRun)
	first, admission := admit(t, app)
	require.Equal(t, application.AnswerSeated, admission.Answer)
	_, admission = admit(t, app)
	require.Equal(t, domain.RejectedFull, admission.Rejection)

	q.room = two
	second, admission := admit(t, app)
	require.Equal(t, application.AnswerSeated, admission.Answer, "a raised quota seats the next run at once")
	require.Equal(t, two, m.computers[cloudID].Capacity)

	q.room = oneRun
	require.NoError(t, app.LeaveDesk(context.Background(), first))
	_, admission = admit(t, app)
	require.Equal(t, application.AnswerRejected, admission.Answer, "the lowered quota has no room left")
	require.Equal(t, domain.RejectedFull, admission.Rejection)

	require.NoError(t, app.LeaveDesk(context.Background(), second))
	require.NoError(t, app.LeaveDesk(context.Background(), second), "leaving again does nothing")
	require.Equal(t, domain.Room{}, m.computers[cloudID].Occupied)
	_, admission = admit(t, app)
	require.Equal(t, application.AnswerSeated, admission.Answer)
	require.Equal(t, oneRun, m.computers[cloudID].Capacity, "the lower Capacity applies once the room fits")
}

// A queuing Cloud whose raised quota makes room for its waiting Desks at the
// next admission seats them in that commit: each records DeskSeated, as
// when a Desk leaves, so its run learns of its room.
func TestARaisedCloudQuotaSeatsTheWaitingDesksAtAdmission(t *testing.T) {
	m := &memory{computers: map[string]domain.Computer{}, desks: map[string]domain.Desk{}}
	queuing, err := domain.NewCloud(cloudID, "Cloud", oneRun, domain.AdmissionQueue)
	require.NoError(t, err)
	m.computers[cloudID] = *queuing
	q, events := &quota{room: oneRun}, &dispatched{}
	app := application.NewApplication(application.Dependencies{Computers: m, Desks: desks{m}, Transactions: inline{}, CloudCapacity: q, Events: events,
		Cloud: application.Cloud{ID: cloudID, Name: "Cloud", RunDemand: oneRun}, Now: time.Now})
	_, admission := admit(t, app)
	require.Equal(t, application.AnswerSeated, admission.Answer)
	waiting, admission := admit(t, app)
	require.Equal(t, application.AnswerWaiting, admission.Answer)

	q.room = domain.Room{MilliCPU: 2000, MemoryBytes: 2 << 30, Desks: 2}
	_, admission = admit(t, app)
	require.Equal(t, application.AnswerWaiting, admission.Answer, "the raised quota holds the seated run and the one it seats")
	require.Equal(t, domain.DeskStateOccupied, m.desks[waiting].State)
	seatings := dispatchedOf[domain.DeskSeated](events)
	require.Len(t, seatings, 1)
	require.Equal(t, waiting, seatings[0].DeskID)
}

// Each answer names what the admitting Computer is, a repeated one too.
func TestRepeatedAdmissionOfADeskReturnsItsAnswer(t *testing.T) {
	app, m, _ := newApp(t, oneRun)
	desk, admission := admit(t, app)
	require.Equal(t, application.Admission{Answer: application.AnswerSeated, Kind: domain.KindCloud}, admission)
	work := m.desks[desk].WorkID
	again, err := app.AdmitRun(context.Background(), application.AdmitRun{ComputerID: cloudID, DeskID: desk, WorkID: work, WorkOwnerID: "owner", StarterID: "owner"})
	require.NoError(t, err)
	require.Equal(t, application.Admission{Answer: application.AnswerSeated, Kind: domain.KindCloud}, again)
	require.Equal(t, oneRun, m.computers[cloudID].Occupied, "a repeated admission claims no more room")
	_, err = app.AdmitRun(context.Background(), application.AdmitRun{ComputerID: cloudID, DeskID: desk, WorkID: uuid.NewString()})
	require.ErrorIs(t, err, domain.ErrDeskTaken)
}

// A Managed Computer below the configured Minimum Version rejects a new run
// as outdated; one at it seats the run.
func TestAManagedComputerBelowTheMinimumVersionTakesNoRun(t *testing.T) {
	m := &memory{computers: map[string]domain.Computer{}, desks: map[string]domain.Desk{}}
	app := application.NewApplication(application.Dependencies{Computers: m, Desks: desks{m}, Transactions: inline{}, CloudCapacity: &quota{room: oneRun}, Events: &dispatched{},
		Cloud: application.Cloud{ID: cloudID, Name: "Cloud", RunDemand: oneRun}, MinimumVersion: "0.4.0", Now: time.Now})
	require.Equal(t, "0.4.0", app.MinimumVersion(), "the machine is told the minimum admission uses")
	laptop := domain.Computer{ID: uuid.NewString(), Kind: domain.KindManaged, OwnerID: "owner", Name: "Laptop", Capacity: domain.Room{Desks: 2}, Policy: domain.AdmissionReject,
		Presence: domain.Presence{Reachable: true}, Versions: domain.ReportedVersions{TalgentComputer: "0.3.9"}, State: domain.StateActive}
	m.computers[laptop.ID] = laptop
	request := application.AdmitRun{ComputerID: laptop.ID, DeskID: uuid.NewString(), WorkID: uuid.NewString(), WorkOwnerID: "owner", StarterID: "owner"}

	admission, err := app.AdmitRun(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, application.Admission{Answer: application.AnswerRejected, Rejection: domain.RejectedOutdated, Kind: domain.KindManaged}, admission)
	require.Empty(t, m.desks, "a rejected run holds no Desk")

	upgraded := m.computers[laptop.ID]
	upgraded.Versions.TalgentComputer = "0.4.0"
	m.computers[laptop.ID] = upgraded
	admission, err = app.AdmitRun(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, application.Admission{Answer: application.AnswerSeated, Kind: domain.KindManaged}, admission)
}
