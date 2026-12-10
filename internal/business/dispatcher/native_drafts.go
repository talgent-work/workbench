package dispatcher

import (
	"context"
	"time"

	"github.com/go-jimu/components/logging"

	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
	streamgatewaypublicv1 "github.com/talgent-work/contracts/gen/go/streamgateway/public/v1"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/nativeprocess"
)

const (
	// draftInterval bounds how often a Work's Message Drafts are published.
	draftInterval = 50 * time.Millisecond
	// draftKeyframeInterval is how often a growing Message Draft is told
	// whole, so a reader that missed frames recovers without Dispatcher
	// keeping any reader's state.
	draftKeyframeInterval = time.Second
)

// draftsTold is what this replica told live readers of a Work's Message
// Drafts on the current attachment. The drafts themselves are stream state.
type draftsTold struct {
	// due wakes the publisher; it holds at most one wake.
	due chan struct{}
	// attachment counts attachments, so a frame published for an earlier one
	// does not count as told to the current one's readers.
	attachment int
	published  map[string]*draftPublication
	// failed are drafts a frame of which could not be published; each
	// failure is logged once per draft.
	failed map[string]bool
}

// draftPublication is what readers were told of one draft.
type draftPublication struct {
	bytes, runes int
	keyframedAt  time.Time
}

// dueDraft is a frame readers are due and what telling it advances.
type dueDraft struct {
	frame *streamgatewaypublicv1.MessageDraftFrame
	// bytes and runes are the draft's told length once the frame is
	// published; a whole frame restarts the keyframe interval.
	bytes, runes int
	whole        bool
	discarded    bool
}

func newDraftsTold() draftsTold {
	return draftsTold{due: make(chan struct{}, 1), published: map[string]*draftPublication{}, failed: map[string]bool{}}
}

// record counts a published frame as told; a frame that failed is not, so the
// draft's next frame holds what readers missed. It reports a draft's first
// failure. The caller holds entry.mu.
func (t *draftsTold) record(due dueDraft, attachment int, now time.Time, err error) bool {
	key := due.frame.GetDraftKey()
	switch {
	case attachment != t.attachment:
		return false
	case err != nil:
		first := !t.failed[key]
		t.failed[key] = true
		return first
	case due.discarded:
		return false
	}
	told := t.published[key]
	if told == nil {
		told = &draftPublication{}
		t.published[key] = told
	}
	told.bytes, told.runes = due.bytes, due.runes
	if due.whole {
		told.keyframedAt = now
	}
	return false
}

// observeDrafts folds a native message into the Work's Message Drafts and
// names the drafts its recorded messages replace. Replayed output rebuilds the
// drafts and tells readers nothing. The caller holds entry.mu.
func (entry *nativeExecution) observeDrafts(native *nativeprocess.Message, messages []*dispatcherpublicv1.UnifiedMessage) {
	entry.Drafts.Record(native, messages)
	if entry.Drafts.Observe(native, entry.Projection.CurrentTurnID) {
		entry.tellDrafts()
	}
}

// tellDrafts wakes the publisher once replay has caught up; until then the
// fold only rebuilds, and keeps what it discards for the attachment to tell.
// The caller holds entry.mu.
func (entry *nativeExecution) tellDrafts() {
	if !entry.attached {
		return
	}
	select {
	case entry.told.due <- struct{}{}:
	default:
	}
}

// restartDrafts makes the next frame of every draft whole, as a new
// attachment's readers may hold nothing of it. The caller holds entry.mu.
func (entry *nativeExecution) restartDrafts() {
	entry.told.attachment++
	clear(entry.told.published)
	entry.tellDrafts()
}

// publishDrafts tells live readers the Work's Message Drafts, at most once
// per draft every draftInterval, apart from reading: a slow or failing
// publication never delays the Harness Output Stream, and a lost frame is
// recovered by the next whole one.
func (m *NativeExecutions) publishDrafts(ctx context.Context, entry *nativeExecution) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-entry.told.due:
		}
		m.publishDueDrafts(ctx, entry)
		select {
		case <-ctx.Done():
			return
		case <-time.After(draftInterval):
		}
	}
}

// publishDueDrafts publishes the frames readers are due now.
func (m *NativeExecutions) publishDueDrafts(ctx context.Context, entry *nativeExecution) {
	now := time.Now()
	entry.mu.Lock()
	due, attachment := entry.dueDrafts(now), entry.told.attachment
	entry.mu.Unlock()
	for _, draft := range due {
		err := m.delivery.PublishDraft(ctx, draft.frame)
		entry.mu.Lock()
		firstFailure := entry.told.record(draft, attachment, now, err)
		entry.mu.Unlock()
		if firstFailure {
			m.logger.WarnContext(ctx, "Message Draft publication failed", "agent_work_id", entry.target.WorkID, "draft_key", draft.frame.GetDraftKey(), logging.Error(err))
		}
	}
}

// dueDrafts are the frames readers have not been told yet: a draft's first
// frame and one every draftKeyframeInterval hold its whole text, others
// continue it, and a discarded draft is told empty. A discarded draft may have
// been told by an earlier attachment, so it is told empty even when this one
// told it nothing; readers ignore an empty frame for a draft they do not
// hold. A draft past the told bound is told nothing. The caller holds
// entry.mu.
func (entry *nativeExecution) dueDrafts(now time.Time) []dueDraft {
	if !entry.attached {
		return nil
	}
	told := &entry.told
	frame := func(turnID, key string, offset int, text string) *streamgatewaypublicv1.MessageDraftFrame {
		return &streamgatewaypublicv1.MessageDraftFrame{AgentWorkId: entry.target.WorkID, TurnId: turnID, DraftKey: key, Offset: uint32(offset), Text: text}
	}
	var due []dueDraft
	kept := map[string]bool{}
	for _, draft := range entry.Drafts.TakeDiscarded() {
		due = append(due, dueDraft{frame: frame(draft.TurnID, draft.Key, 0, ""), discarded: true})
		kept[draft.Key] = true
	}
	for _, draft := range entry.Drafts.Live() {
		if draft.Untold() {
			continue
		}
		kept[draft.Key] = true
		text := draft.Text()
		published := told.published[draft.Key]
		next := dueDraft{bytes: len(text), runes: draft.Length()}
		switch {
		case published == nil && text == "":
			continue
		case published != nil && published.bytes == len(text):
			continue
		case published == nil || now.Sub(published.keyframedAt) >= draftKeyframeInterval:
			next.frame, next.whole = frame(draft.TurnID, draft.Key, 0, text), true
		default:
			next.frame = frame(draft.TurnID, draft.Key, published.runes, text[published.bytes:])
		}
		due = append(due, next)
	}
	for key := range told.published {
		if !kept[key] {
			delete(told.published, key)
		}
	}
	for key := range told.failed {
		if !kept[key] {
			delete(told.failed, key)
		}
	}
	return due
}
