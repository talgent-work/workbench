package application

import (
	"context"

	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

// fileChanged records the File Changed of a change Storage carried out, by
// writer, and dispatches it to Storage's Outbox, whose publication publishes
// it until the broker accepts it.
//
// Storage's file system is the record of its files, so the change has no
// transaction to join: the event is recorded in a transaction of its own
// right after the change, and a process that stops between the two loses
// that change's message. An error means the change stands but its message
// was not recorded; the caller returns it, so the writer learns of it.
func (a *Application) fileChanged(ctx context.Context, directory domain.DirectoryID, name, previousName string, operation domain.FileOperation, writer domain.FileWriter) error {
	changed := domain.RecordFileChanged(directory, name, previousName, operation, writer, a.now())
	return a.transactions.Within(ctx, func(ctx context.Context) error {
		return a.events.DispatchAll(ctx, []domain.Event{changed})
	})
}
