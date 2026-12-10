package domain

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	domainevent "github.com/go-jimu/components/event"
	"github.com/google/uuid"
)

type EventKind = domainevent.Kind
type Event = domainevent.Event

// newEventID gives an event Storage records its EventID: a UUIDv7.
// An event carries its EventID and OccurredAt under the JSON names its
// Outbox record keeps; its handlers and its publication read both from it,
// never from the clock, so every retry builds the same result.
func newEventID() string { return uuid.Must(uuid.NewV7()).String() }

const EventKindFileChanged EventKind = "storage.file.changed"

// FileOperation is how a file Storage wrote changed.
type FileOperation string

const (
	FileCreated  FileOperation = "created"
	FileReplaced FileOperation = "replaced"
	FileRenamed  FileOperation = "renamed"
	FileDeleted  FileOperation = "deleted"
)

// WrittenOperation is the operation a committed write was.
func WrittenOperation(replace bool) FileOperation {
	if replace {
		return FileReplaced
	}
	return FileCreated
}

// FileChanged records one change of a file Storage carried out: its
// Directory, its writer and which file, never its content. Storage publishes
// it as the File Changed Published Fact, keyed by its Directory.
type FileChanged struct {
	EventID        string      `json:"event_id"`
	OccurredAt     time.Time   `json:"occurred_at"`
	DirectoryOwner []OwnerFact `json:"directory_owner"`
	DirectoryName  string      `json:"directory_name"`
	// Name is the file's name after the change; PreviousName is the former
	// name of a renamed file.
	Name                string        `json:"name"`
	PreviousName        string        `json:"previous_name,omitempty"`
	Operation           FileOperation `json:"operation"`
	WriterUserID        string        `json:"writer_user_id,omitempty"`
	WriterWorkID        string        `json:"writer_work_id,omitempty"`
	WriterApplicationID string        `json:"writer_application_id,omitempty"`
}

// ErrInvalidFileChanged reports a File Changed that names no file, no
// Directory or no operation.
var ErrInvalidFileChanged = errors.New("storage: a file change names its Directory, its file and its operation")

// RecordFileChanged records that writer changed the file name of directory by
// operation at at; previousName is the former name of a renamed file.
func RecordFileChanged(directory DirectoryID, name, previousName string, operation FileOperation, writer FileWriter, at time.Time) FileChanged {
	return FileChanged{
		EventID: newEventID(), OccurredAt: at.UTC(),
		DirectoryOwner: directory.Owner.Facts(),
		DirectoryName:  directory.Name,
		Name:           name, PreviousName: previousName, Operation: operation,
		WriterUserID: writer.UserID(), WriterWorkID: writer.WorkID(), WriterApplicationID: writer.ApplicationID(),
	}
}

func (FileChanged) Kind() EventKind { return EventKindFileChanged }

// Key is the Directory's key, which orders its changes.
func (e FileChanged) Key() string { return directoryKey(e.DirectoryOwner, e.DirectoryName) }

// Validate rejects a change that names no file, no Directory or no
// operation, which nothing can publish.
func (e FileChanged) Validate() error {
	if e.DirectoryName == "" || len(e.DirectoryOwner) == 0 || e.Name == "" || !slices.Contains([]FileOperation{FileCreated, FileReplaced, FileRenamed, FileDeleted}, e.Operation) {
		return ErrInvalidFileChanged
	}
	return nil
}

// Key names the Directory in one unambiguous string: its owner's facts as
// condition=value joined by ",", then "/" and its name, each part escaped.
// It keys the Directory's messages and tasks.
func (id DirectoryID) Key() string { return directoryKey(id.Owner.Facts(), id.Name) }

func directoryKey(facts []OwnerFact, name string) string {
	written := make([]string, 0, len(facts))
	for _, fact := range facts {
		written = append(written, url.QueryEscape(fact.Condition)+"="+url.QueryEscape(fact.Value))
	}
	return strings.Join(written, ",") + "/" + url.QueryEscape(name)
}
