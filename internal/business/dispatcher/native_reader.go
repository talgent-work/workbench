package dispatcher

import (
	"context"
	"errors"
	"time"

	"github.com/go-jimu/components/logging"

	"github.com/talgent-work/workbench/internal/business/dispatcher/application/command"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/nativeprocess"
	"github.com/talgent-work/workbench/internal/pkg/execd"
)

// snapshotInterval bounds how much a replay repeats when nothing else marked a
// boundary: a changed state is snapshotted at least this often.
const snapshotInterval = 30 * time.Second

// attachTimeout bounds attaching to the process's output stream. Readiness
// has no bound here: a Harness that never becomes ready fails its start at
// the Startup Deadline, which Agent owns.
const attachTimeout = 30 * time.Second

func (m *NativeExecutions) run(entry *nativeExecution, client *execd.Client) {
	defer m.workers.Done()
	defer close(entry.done)
	ctx := entry.ctx
	defer entry.cancel(nil)
	entry.mu.Lock()
	entry.reading = true
	entry.mu.Unlock()
	go m.snapshotPeriodically(ctx, entry)
	drafting, stopDrafting := context.WithCancel(ctx)
	drafted := make(chan struct{})
	go func() {
		defer close(drafted)
		m.publishDrafts(drafting, entry)
	}()
	err := m.consume(ctx, entry, client)
	stopDrafting()
	<-drafted
	entry.mu.Lock()
	ended := err == nil && entry.Exited
	entry.mu.Unlock()
	if ended {
		// The process exited: readers are told at once that its drafts are
		// gone, before the exit is acknowledged and reading stops.
		m.publishDueDrafts(context.WithoutCancel(ctx), entry)
	}
	entry.mu.Lock()
	held := entry.attached
	entry.attached, entry.broken = false, true
	for id, response := range entry.settings {
		response <- settingResult{err: command.ErrExecutionNotReady}
		delete(entry.settings, id)
	}
	exited := entry.Exited
	entry.mu.Unlock()
	cause := context.Cause(ctx)
	switch {
	case errors.Is(cause, errHandover):
		// Shutdown snapshots, drains feedback and releases the stream.
		return
	case errors.Is(cause, errFenced), m.ctx.Err() != nil:
		// Another replica owns the stream now; this one writes nothing more.
		m.end(entry, false)
		return
	case exited && err == nil:
		m.awaitExitAcknowledgement(ctx, entry)
		return
	}
	if cause != nil {
		err = cause
	}
	// The sandbox side failed. Keep the snapshot so the next Connect resumes,
	// give the stream up and let Agent decide whether to connect again.
	m.logger.InfoContext(context.Background(), "native execution connection ended", "agent_work_id", entry.target.WorkID, "process_id", entry.target.ProcessID, logging.Error(err))
	entry.mu.Lock()
	m.attachmentEnded(entry, held, time.Now())
	entry.mu.Unlock()
	m.endAbandoned(entry)
	m.reportConnectionEnded(entry.target)
}

// awaitExitAcknowledgement gives the stream up once Agent applied the exit
// fact. A handover or takeover before that redelivers it from the snapshot,
// and so does the next connection when its delivery was given up.
func (m *NativeExecutions) awaitExitAcknowledgement(ctx context.Context, entry *nativeExecution) {
	select {
	case <-entry.feedback.exited:
	case <-entry.feedback.undelivered:
		m.endAbandoned(entry)
		m.reportConnectionEnded(entry.target)
		return
	case <-ctx.Done():
		if errors.Is(context.Cause(ctx), errHandover) {
			return
		}
		m.end(entry, false)
		return
	}
	entry.mu.Lock()
	entry.ExitAcknowledged = true
	entry.mu.Unlock()
	release, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	// The process ended, but the Harness Session can resume in a new process.
	// Retain its task state and attribution until the snapshot TTL.
	if err := m.ownership.Abandon(release, entry.target.WorkID, entry.gen); err != nil {
		m.logger.WarnContext(release, "acknowledged stream was not released", "agent_work_id", entry.target.WorkID, logging.Error(err))
	}
	m.end(entry, true)
}

func (m *NativeExecutions) endAbandoned(entry *nativeExecution) {
	release, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	entry.mu.Lock()
	entry.GiveUpReading()
	_ = m.snapshot(release, entry)
	entry.mu.Unlock()
	entry.feedback.drain(release)
	if err := m.ownership.Abandon(release, entry.target.WorkID, entry.gen); err != nil {
		m.logger.WarnContext(release, "ended stream was not given up", "agent_work_id", entry.target.WorkID, logging.Error(err))
	}
	m.end(entry, true)
}

// end forgets an entry; delivered drains its feedback first.
func (m *NativeExecutions) end(entry *nativeExecution, drainFeedback bool) {
	if drainFeedback {
		drain, done := context.WithTimeout(context.Background(), 5*time.Second)
		entry.feedback.drain(drain)
		done()
	}
	entry.feedback.close()
	m.forget(entry, entry.target.WorkID)
}

// reportConnectionEnded tells Agent the sandbox side of a still running
// process failed, so Agent can connect again. A lost report is recovered by
// Agent's sweep, which finds the Work without a live owner.
func (m *NativeExecutions) reportConnectionEnded(target command.ConnectExecution) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.feedback.ReportConnectionEnded(ctx, target.WorkID, target.ProcessID); err != nil {
		m.logger.WarnContext(ctx, "native execution connection end was not reported", "agent_work_id", target.WorkID, "process_id", target.ProcessID, logging.Error(err))
	}
}

func (m *NativeExecutions) snapshotPeriodically(ctx context.Context, entry *nativeExecution) {
	ticker := time.NewTicker(snapshotInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			entry.mu.Lock()
			if entry.dirty && !entry.broken {
				_ = m.snapshot(ctx, entry)
			}
			entry.mu.Unlock()
		}
	}
}

func (m *NativeExecutions) consume(ctx context.Context, entry *nativeExecution, client *execd.Client) error {
	entry.mu.Lock()
	if entry.Exited {
		// Resumed after the exit, before Agent acknowledged it.
		err := m.reportExit(ctx, entry)
		entry.mu.Unlock()
		return err
	}
	offset := entry.Offset
	entry.mu.Unlock()
	attach, done := context.WithTimeout(ctx, attachTimeout)
	pipe, err := client.Attach(attach, entry.target.ProcessID, offset)
	done()
	if err != nil {
		return err
	}
	connection := nativeprocess.NewConnection(pipe, entry.target.NativeSessionID, offset)
	defer connection.Close()
	entry.mu.Lock()
	entry.connection = connection
	entry.mu.Unlock()
	initializeID := "initialize-" + entry.target.ProcessID
	for {
		event, err := connection.Receive(ctx)
		if err != nil {
			return err
		}
		entry.mu.Lock()
		err = m.applyEvent(ctx, entry, initializeID, event)
		entry.mu.Unlock()
		if err != nil {
			return err
		}
		if event.Kind == "exit" {
			return nil
		}
	}
}

// report queues an observation for Agent; the caller holds entry.mu.
func (m *NativeExecutions) report(entry *nativeExecution, observation command.ExecutionObservation) {
	observation.RequiredInteractionIDs = entry.PendingInteractions()
	if observation.ObservationSequence == 0 {
		observation.ObservationSequence = entry.Offset
	}
	observation.WorkID, observation.ProcessID = entry.target.WorkID, entry.target.ProcessID
	entry.feedback.push(observation)
}
