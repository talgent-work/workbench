package messagehandler

import (
	"context"
	"fmt"

	"github.com/go-jimu/components/message"

	storageintegrationv1 "github.com/talgent-work/contracts/gen/go/storage/integration/v1"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// InputChanges follows a change of the files in a Directory.
type InputChanges interface {
	InputsChanged(ctx context.Context, change domain.InputChange) error
}

// fileOperations are the operations of Storage's contract, as Agent names
// them.
var fileOperations = map[storageintegrationv1.FileOperation]domain.FileOperation{
	storageintegrationv1.FileOperation_FILE_OPERATION_CREATED:  domain.FileAdded,
	storageintegrationv1.FileOperation_FILE_OPERATION_REPLACED: domain.FileReplaced,
	storageintegrationv1.FileOperation_FILE_OPERATION_RENAMED:  domain.FileRenamed,
	storageintegrationv1.FileOperation_FILE_OPERATION_DELETED:  domain.FileDeleted,
}

// FileChangedHandler receives Storage's File Changed. Agent claims the
// Directory by its owner and name whatever the operation; only the Works
// reading it as their located inputs follow it.
type FileChangedHandler struct {
	changes InputChanges
}

func NewFileChangedHandler(changes InputChanges) *FileChangedHandler {
	return &FileChangedHandler{changes: changes}
}

// Handle tells the Works reading the Directory of the change. A Directory
// without an owner is no one's inputs, and its change reaches no Work. A
// change that names no file, operation or time can never be told: it breaks
// Storage's contract and fails for good.
func (h *FileChangedHandler) Handle(ctx context.Context, _ message.Message, changed *storageintegrationv1.FileChangedV1) error {
	directory := domain.Directory{Name: changed.GetDirectory().GetName()}
	for _, owner := range changed.GetDirectory().GetOwner() {
		directory.Owner = append(directory.Owner, domain.OwnerFact{Condition: domain.LocatorCondition(owner.GetCondition()), Value: owner.GetValue()})
	}
	if !directory.Present() || len(directory.Owner) == 0 {
		return nil
	}
	change := domain.InputChange{ID: changed.GetEventId(), Directory: directory, File: changed.GetName(), PreviousFile: changed.GetPreviousName(), Operation: fileOperations[changed.GetOperation()]}
	if changed.GetOccurredAt() != nil {
		change.At = changed.GetOccurredAt().AsTime()
	}
	if err := change.Validate(); err != nil {
		return fmt.Errorf("%w: agent file changed %q: %w", message.ErrPermanent, change.ID, err)
	}
	return h.changes.InputsChanged(ctx, change)
}
