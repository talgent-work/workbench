// Package publication is every Integration Message Storage publishes: each
// is bound to Storage's Outbox under a stable name, so its Relay publishes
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

	storageintegrationv1 "github.com/talgent-work/contracts/gen/go/storage/integration/v1"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

// FileChanged names the binding that publishes File Changed. Names key the
// Outbox records, so they never change.
const FileChanged = "storage.publish-file-changed"

// Bind binds every message Storage publishes to its Outbox.
func Bind(ob *outbox.Outbox, pub message.Publisher) error {
	return errors.Join(
		publish.Bind(ob, FileChanged, pub, TranslateFileChanged),
	)
}

// TranslateFileChanged publishes a file change as File Changed, keyed by its
// Directory, so one Directory's changes keep their order; consumers also
// order them by their time-ordered event ids.
func TranslateFileChanged(changed domain.FileChanged) publish.Outgoing {
	directory := &storageintegrationv1.Directory{Name: changed.DirectoryName}
	for _, fact := range changed.DirectoryOwner {
		directory.Owner = append(directory.Owner, &storageintegrationv1.OwnerFact{Condition: fact.Condition, Value: fact.Value})
	}
	return publish.Outgoing{
		FactID: changed.EventID,
		Payload: &storageintegrationv1.FileChangedV1{
			EventId:            changed.EventID,
			OccurredAt:         timestamppb.New(changed.OccurredAt),
			Directory:          directory,
			Name:               changed.Name,
			PreviousName:       changed.PreviousName,
			Operation:          fileOperations[changed.Operation],
			ActorUserId:        changed.WriterUserID,
			ActorWorkId:        changed.WriterWorkID,
			ActorApplicationId: changed.WriterApplicationID,
		},
		Key:        changed.Key(),
		OccurredAt: changed.OccurredAt,
	}
}

var fileOperations = map[domain.FileOperation]storageintegrationv1.FileOperation{
	domain.FileCreated:  storageintegrationv1.FileOperation_FILE_OPERATION_CREATED,
	domain.FileReplaced: storageintegrationv1.FileOperation_FILE_OPERATION_REPLACED,
	domain.FileRenamed:  storageintegrationv1.FileOperation_FILE_OPERATION_RENAMED,
	domain.FileDeleted:  storageintegrationv1.FileOperation_FILE_OPERATION_DELETED,
}
