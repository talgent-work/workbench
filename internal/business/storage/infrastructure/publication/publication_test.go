package publication_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storageintegrationv1 "github.com/talgent-work/contracts/gen/go/storage/integration/v1"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
	"github.com/talgent-work/workbench/internal/business/storage/infrastructure/publication"
	"github.com/talgent-work/workbench/internal/testsupport/publicationtest"
)

// A file change is published as File Changed, keyed by its Directory, under
// the event's identity and time, so every retry is the same message.
func TestFileChangedIsPublishedFromTheChange(t *testing.T) {
	relay := publicationtest.Start(t, publication.Bind)
	owner, err := domain.NewDirectoryOwner([]domain.OwnerFact{{Condition: "subject", Value: "case:1"}})
	require.NoError(t, err)
	directory, err := domain.NewDirectoryID(owner, "inputs")
	require.NoError(t, err)
	writer, err := domain.AdmittedWriter(domain.Actor{ApplicationID: "application-1"})
	require.NoError(t, err)
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	changed := domain.RecordFileChanged(directory, "b.md", "a.md", domain.FileRenamed, writer, at)

	msg := relay.Publish(t, publication.FileChanged, changed)
	relay.PublishTwice(t, publication.FileChanged, changed)

	require.Equal(t, `subject=case%3A1/inputs`, msg.Key(), "keyed by the Directory, as its tasks are")
	require.Equal(t, directory.Key(), msg.Key())
	require.Equal(t, at, msg.OccurredAt())
	require.NotEmpty(t, msg.ID(), "the message ID is the event's Delivery key")
	payload, ok := msg.Payload().(*storageintegrationv1.FileChangedV1)
	require.True(t, ok)
	require.Equal(t, changed.EventID, payload.GetEventId())
	require.Equal(t, at, payload.GetOccurredAt().AsTime())
	require.Equal(t, "inputs", payload.GetDirectory().GetName())
	require.Equal(t, "subject", payload.GetDirectory().GetOwner()[0].GetCondition())
	require.Equal(t, "case:1", payload.GetDirectory().GetOwner()[0].GetValue())
	require.Equal(t, "b.md", payload.GetName())
	require.Equal(t, "a.md", payload.GetPreviousName())
	require.Equal(t, storageintegrationv1.FileOperation_FILE_OPERATION_RENAMED, payload.GetOperation())
	require.Equal(t, "application-1", payload.GetActorApplicationId())
	require.Empty(t, payload.GetActorUserId())
	require.Empty(t, payload.GetActorWorkId())
	require.Equal(t, []string{publication.FileChanged}, relay.Handlers(), "every message Storage publishes is bound")
}

// Every operation maps to its contract value; none publishes as unspecified.
func TestEveryFileOperationIsPublishedAsItself(t *testing.T) {
	owner, err := domain.NewDirectoryOwner([]domain.OwnerFact{{Condition: "subject", Value: "case:1"}})
	require.NoError(t, err)
	directory, err := domain.NewDirectoryID(owner, "inputs")
	require.NoError(t, err)
	writer, err := domain.WorkWriter("work-1")
	require.NoError(t, err)
	for operation, published := range map[domain.FileOperation]storageintegrationv1.FileOperation{
		domain.FileCreated:  storageintegrationv1.FileOperation_FILE_OPERATION_CREATED,
		domain.FileReplaced: storageintegrationv1.FileOperation_FILE_OPERATION_REPLACED,
		domain.FileRenamed:  storageintegrationv1.FileOperation_FILE_OPERATION_RENAMED,
		domain.FileDeleted:  storageintegrationv1.FileOperation_FILE_OPERATION_DELETED,
	} {
		outgoing := publication.TranslateFileChanged(domain.RecordFileChanged(directory, "a.md", "", operation, writer, time.Now()))
		require.Equal(t, published, outgoing.Payload.(*storageintegrationv1.FileChangedV1).GetOperation())
	}
}
