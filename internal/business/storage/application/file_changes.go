package application

import (
	"context"
	"log/slog"
	"time"

	"github.com/go-jimu/components/logging"

	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

// recordTimeout bounds the recording of one File Changed.
const recordTimeout = 10 * time.Second

// fileChanged records the File Changed of a change Storage carried out, by
// writer, and dispatches it to Storage's Outbox, whose publication publishes
// it until the broker accepts it.
//
// Storage's file system is the record of its files, so the change has no
// transaction to join: the event is recorded in a transaction of its own
// right after the change, on a context the writer's cancellation does not
// end, within recordTimeout. A process that stops between the two loses that
// change's message. The change stands whatever the recording's outcome and a
// retry of the writer's request cannot carry it out again, so a failure to
// record it is logged at Error, naming the file, and the change succeeds.
func (a *Application) fileChanged(ctx context.Context, directory domain.DirectoryID, name, previousName string, operation domain.FileOperation, writer domain.FileWriter) {
	changed := domain.RecordFileChanged(directory, name, previousName, operation, writer, a.now())
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	err := a.transactions.Within(ctx, func(ctx context.Context) error {
		return a.events.DispatchAll(ctx, []domain.Event{changed})
	})
	if err != nil {
		a.logger.ErrorContext(ctx, "storage file change not recorded; its message is lost",
			slog.String("directory", directory.Key()), slog.String("file", name), slog.String("previous_file", previousName),
			slog.String("operation", string(operation)), logging.Error(err))
	}
}
