//go:build integration

package storage

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	storageintegrationv1 "github.com/talgent-work/contracts/gen/go/storage/integration/v1"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
)

// A carried out change is recorded in Storage's Outbox right after it, and
// the Relay publishes it until the broker accepts it: a broker that is down
// delays the fact and never loses it, nor holds the writer.
func TestAFileChangeIsPublishedOnceTheBrokerAcceptsIt(t *testing.T) {
	f := newFixture(t)
	token := f.open(fileSpace(caseInputs))
	f.published.Fail(true)

	require.Equal(t, http.StatusOK, f.upload(caseInputs, token, "a.md", "a", false).StatusCode, "the upload does not wait for the broker")
	require.Equal(t, 1, f.outboxRecords(), "the change is recorded")
	f.published.Never(t)

	f.published.Fail(false)
	messages := f.published.Await(t, 1)
	require.Len(t, messages, 1)
	require.Equal(t, `subject=case%3A1/inputs`, messages[0].Key())
	change := messages[0].Payload().(*storageintegrationv1.FileChangedV1)
	require.Equal(t, "a.md", change.GetName())
	require.Equal(t, storageintegrationv1.FileOperation_FILE_OPERATION_CREATED, change.GetOperation())
	require.Equal(t, change.GetOccurredAt().AsTime(), messages[0].OccurredAt(), "the message is the event's time")
}

// Storage's files are their own record, so a change that is carried out
// stands even when its event cannot be recorded; the writer learns of it,
// and nothing is published for it.
func TestAChangeWhoseEventIsNotRecordedStandsAndFails(t *testing.T) {
	f := newFixture(t)
	token := f.open(fileSpace(caseInputs))
	require.Equal(t, http.StatusOK, f.upload(caseInputs, token, "a.md", "a", false).StatusCode)
	f.published.Await(t, 1)

	f.events.failing.Store(true)
	_, err := f.app.RenameFile(t.Context(), at(caseInputs, "a.md"), token, "b.md", domain.Actor{UserID: "user-1"})
	require.Error(t, err)
	f.events.failing.Store(false)

	require.Contains(t, f.files(caseInputs), "b.md", "the rename stands")
	require.Equal(t, 1, f.outboxRecords(), "only the upload is recorded")
	require.Len(t, f.published.Messages(), 1)
}

// outboxRecords counts the records in Storage's Outbox table.
func (f *fixture) outboxRecords() int {
	f.t.Helper()
	count, err := f.engine.Table(eventbus.OutboxTable(Context)).Count()
	require.NoError(f.t, err)
	return int(count)
}
