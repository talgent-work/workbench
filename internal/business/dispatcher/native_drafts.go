package dispatcher

import (
	"context"
	"time"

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
	due       chan struct{}
	published map[string]*draftPublication
}

type draftPublication struct {
	bytes, runes int
	keyframedAt  time.Time
}

func newDraftsTold() draftsTold {
	return draftsTold{due: make(chan struct{}, 1), published: map[string]*draftPublication{}}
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
// fold only rebuilds. The caller holds entry.mu.
func (entry *nativeExecution) tellDrafts() {
	if !entry.attached {
		entry.Drafts.TakeDiscarded()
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
	clear(entry.told.published)
	entry.tellDrafts()
}

// publishDrafts tells live readers the Work's Message Drafts, at most once
// per draft every draftInterval, apart from reading: a slow or failing
// publication never delays the Harness Output Stream, and a lost frame is
// recovered by the next whole one.
func (m *NativeExecutions) publishDrafts(ctx context.Context, entry *nativeExecution) {
	failing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-entry.told.due:
		}
		entry.mu.Lock()
		frames := entry.dueDraftFrames(time.Now())
		entry.mu.Unlock()
		for _, frame := range frames {
			err := m.delivery.PublishDraft(ctx, frame)
			if err != nil && !failing {
				m.logger.WarnContext(ctx, "Message Draft publication failed", "agent_work_id", entry.target.WorkID, "error", err)
			}
			failing = err != nil
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(draftInterval):
		}
	}
}

// dueDraftFrames are the frames readers have not been told yet: a draft's
// first frame and one every draftKeyframeInterval hold its whole text, others
// continue it, and a discarded draft readers saw is told empty. A draft whose
// text a bounded snapshot dropped is told nothing. The caller holds entry.mu.
func (entry *nativeExecution) dueDraftFrames(now time.Time) []*streamgatewaypublicv1.MessageDraftFrame {
	if !entry.attached {
		entry.Drafts.TakeDiscarded()
		return nil
	}
	published := entry.told.published
	frame := func(draft *nativeprocess.MessageDraft, offset int, text string) *streamgatewaypublicv1.MessageDraftFrame {
		return &streamgatewaypublicv1.MessageDraftFrame{AgentWorkId: entry.target.WorkID, TurnId: draft.TurnID, DraftKey: draft.Key, Offset: uint32(offset), Text: text}
	}
	var frames []*streamgatewaypublicv1.MessageDraftFrame
	for _, draft := range entry.Drafts.TakeDiscarded() {
		if _, seen := published[draft.Key]; seen {
			frames = append(frames, frame(draft, 0, ""))
			delete(published, draft.Key)
		}
	}
	live := map[string]bool{}
	for _, draft := range entry.Drafts.Live() {
		if draft.Untold() {
			continue
		}
		live[draft.Key] = true
		text := draft.Text()
		told := published[draft.Key]
		switch {
		case told == nil && text == "":
			continue
		case told == nil:
			told = &draftPublication{}
			published[draft.Key] = told
		case told.bytes == len(text):
			continue
		}
		if told.keyframedAt.IsZero() || now.Sub(told.keyframedAt) >= draftKeyframeInterval {
			frames = append(frames, frame(draft, 0, text))
			told.keyframedAt = now
		} else {
			frames = append(frames, frame(draft, told.runes, text[told.bytes:]))
		}
		told.bytes, told.runes = len(text), draft.Length()
	}
	for key := range published {
		if !live[key] {
			delete(published, key)
		}
	}
	return frames
}
