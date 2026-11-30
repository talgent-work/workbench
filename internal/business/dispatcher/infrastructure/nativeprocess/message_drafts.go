package nativeprocess

import (
	"strconv"
	"strings"
	"unicode/utf8"

	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
)

// MessageDrafts folds the root Agent's text deltas into Message Drafts: the
// assistant text the Harness is still generating. One Message Draft becomes
// one assistant-text UnifiedMessage, so it spans the run of text blocks the
// recorded message merges, which a tool call ends. A replay rebuilds it, and
// the stream's snapshot keeps the drafts still being generated, so a replica
// resuming mid-draft keeps streaming it.
type MessageDrafts struct {
	// messageID is the model message whose start this fold saw; a draft is
	// only kept from its start, so its text is never a fragment.
	messageID string
	turnID    string
	// open is the run that a following text block of the message joins.
	open *MessageDraft
	// blocks are the drafts of the message's text blocks, by block index.
	blocks map[int]*MessageDraft
	// live are the drafts no recorded message replaced yet, in order.
	live []*MessageDraft
	// discarded are drafts with text that no recorded message will replace,
	// not yet taken to be told empty: a replay keeps the latest
	// discardedDraftsKept of them for the attachment that follows it.
	discarded []DiscardedDraft
}

// discardedDraftsKept bounds the discarded drafts awaiting an attachment.
// Older ones belong to Turns whose results readers already applied.
const discardedDraftsKept = 32

// DiscardedDraft names a Message Draft no recorded message will replace.
type DiscardedDraft struct {
	Key    string
	TurnID string
}

// MessageDraft is one Message Draft's text so far.
type MessageDraft struct {
	Key    string
	TurnID string
	text   strings.Builder
	runes  int
	// joined marks a following text block, which the recorded message keeps
	// as its own block and readers show after a blank line.
	joined bool
	// untold marks a draft whose text passed draftTextBytes or a bounded
	// snapshot dropped: readers are told nothing more of it, and its recorded
	// message still replaces it.
	untold bool
}

// draftTextBytes bounds the text a Message Draft is told with, so a frame
// stays within the live path's payload limit and a long reply's whole-text
// frames stay bounded. A draft passing it is told no further.
const draftTextBytes = 256 << 10

// Text is the draft's text so far.
func (d *MessageDraft) Text() string { return d.text.String() }

// Length is the draft's length in Unicode code points.
func (d *MessageDraft) Length() int { return d.runes }

// Untold reports that readers can no longer be told the draft's text.
func (d *MessageDraft) Untold() bool { return d.untold }

// Observe folds one native message and reports whether readers have
// something to be told: a draft's text grew or a draft was discarded. turnID
// is the Turn the message belongs to.
func (f *MessageDrafts) Observe(native *Message, turnID string) bool {
	if native.ParentToolUseID != "" || native.AgentID != "" {
		return false
	}
	switch native.Type {
	case "result":
		// A finished Turn ends its drafts: those its recorded messages did
		// not replace, such as a cancelled Turn's text or a final reply the
		// result repeats, are discarded.
		return f.End()
	case "stream_event":
	default:
		return false
	}
	event := &native.Event
	switch event.Type {
	case "message_start":
		// A new model message in the Turn replaces any earlier one the
		// Harness abandoned, such as a request it retried.
		abandoned := f.End()
		f.reset(event.Message.ID)
		f.turnID = turnID
		return abandoned
	case "content_block_start":
		if f.messageID == "" {
			return false
		}
		switch event.ContentBlock.Type {
		case "text":
			if f.open == nil {
				f.open = &MessageDraft{Key: f.messageID + ":" + strconv.Itoa(event.Index), TurnID: f.turnID}
				f.live = append(f.live, f.open)
			} else {
				f.open.joined = f.open.runes > 0
			}
			f.blocks[event.Index] = f.open
		case "tool_use":
			f.open = nil
		}
	case "content_block_delta":
		draft := f.blocks[event.Index]
		if event.Delta.Type != "text_delta" || event.Delta.Text == "" || draft == nil || !f.isLive(draft) {
			return false
		}
		separator := ""
		if draft.joined {
			separator, draft.joined = "\n\n", false
		}
		draft.runes += len(separator) + utf8.RuneCountInString(event.Delta.Text)
		if draft.untold {
			return false
		}
		if draft.text.Len()+len(separator)+len(event.Delta.Text) > draftTextBytes {
			// Readers keep the text they hold until the recorded message
			// replaces it, and frames stay far below the live path's limit.
			draft.untold = true
			draft.text.Reset()
			return false
		}
		draft.text.WriteString(separator)
		draft.text.WriteString(event.Delta.Text)
		return true
	}
	return false
}

// Record names, on each recorded assistant text of a root assistant message,
// the Message Draft it replaces, and ends that draft. Recorded messages
// arrive in the order of their blocks, so each run of text replaces the
// message's oldest live draft.
func (f *MessageDrafts) Record(native *Message, messages []*dispatcherpublicv1.UnifiedMessage) {
	if native.Type != "assistant" || native.ParentToolUseID != "" || native.AgentID != "" || f.messageID == "" || native.Message.ID != f.messageID {
		return
	}
	for _, message := range messages {
		payload := message.GetMessage()
		if message.Kind != dispatcherpublicv1.UnifiedMessageKind_UNIFIED_MESSAGE_KIND_ASSISTANT || payload == nil || len(f.live) == 0 {
			continue
		}
		draft := f.live[0]
		f.live = f.live[1:]
		if f.open == draft {
			f.open = nil
		}
		if draft.runes > 0 {
			payload.DraftKey = draft.Key
		}
	}
}

// Live are the drafts still being generated, in order.
func (f *MessageDrafts) Live() []*MessageDraft { return f.live }

// End discards every live draft, as when the process exits, and reports
// whether any of them held text readers must be told is gone.
func (f *MessageDrafts) End() bool {
	discarded := false
	for _, draft := range f.live {
		if draft.runes > 0 {
			f.discarded = append(f.discarded, DiscardedDraft{Key: draft.Key, TurnID: draft.TurnID})
			discarded = true
			if len(f.discarded) > discardedDraftsKept {
				f.discarded = f.discarded[len(f.discarded)-discardedDraftsKept:]
			}
		}
	}
	f.reset("")
	return discarded
}

// TakeDiscarded returns the drafts discarded since the last call: no recorded
// message will replace them.
func (f *MessageDrafts) TakeDiscarded() []DiscardedDraft {
	discarded := f.discarded
	f.discarded = nil
	return discarded
}

func (f *MessageDrafts) isLive(draft *MessageDraft) bool {
	for _, live := range f.live {
		if live == draft {
			return true
		}
	}
	return false
}

func (f *MessageDrafts) reset(messageID string) {
	f.messageID, f.turnID, f.open, f.live = messageID, "", nil, nil
	f.blocks = map[int]*MessageDraft{}
}
