package eventhandler_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/go-jimu/components/event/outbox"
	"github.com/go-jimu/components/message"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/marketplace/application/eventhandler"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
	"github.com/talgent-work/workbench/internal/pkg/occurrence"
	"github.com/talgent-work/workbench/internal/testsupport/publicationtest"
)

// removals answers each removal with the next of its failures, then nil.
type removals struct {
	mu       sync.Mutex
	failures []error
	removed  []domain.PrivateConnectorDeleted
}

func (r *removals) RemoveDeletedConnectorInstallation(_ context.Context, deleted domain.PrivateConnectorDeleted) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removed = append(r.removed, deleted)
	if len(r.failures) == 0 {
		return nil
	}
	err := r.failures[0]
	r.failures = r.failures[1:]
	return err
}

func (r *removals) calls() []domain.PrivateConnectorDeleted {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]domain.PrivateConnectorDeleted(nil), r.removed...)
}

// A committed deletion's installation is removed after the commit, under the
// handler's stable name; a failed removal is run again until it succeeds,
// with the same event.
func TestADeletedConnectorsInstallationIsRemovedUntilItSucceeds(t *testing.T) {
	use := &removals{failures: []error{errors.New("database unavailable")}}
	relay := publicationtest.Start(t, func(ob *outbox.Outbox, _ message.Publisher) error {
		return outbox.Bind(ob, eventhandler.RemoveDeletedConnectorInstallationName, eventhandler.NewRemoveDeletedConnectorInstallation(use).Handle)
	})
	deleted := domain.PrivateConnectorDeleted{Occurrence: occurrence.Now(), ConnectorID: "connector", OwnerID: "owner"}

	relay.Commit(t, deleted)

	require.Eventually(t, func() bool { return len(use.calls()) == 2 }, 10*time.Second, 10*time.Millisecond, "the failed removal runs again")
	calls := use.calls()
	require.Equal(t, calls[0], calls[1])
	require.Equal(t, deleted.ConnectorID, calls[0].ConnectorID)
	require.Equal(t, []string{eventhandler.RemoveDeletedConnectorInstallationName}, relay.Handlers())
}
