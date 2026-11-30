package nativeprocess

import (
	"encoding/json"

	"github.com/samber/oops"
)

// draftSnapshotBytes bounds the draft text a snapshot keeps. A draft whose
// text would pass it is kept without its text: the replica resuming from the
// snapshot still names it on its recorded message, but tells readers nothing
// more of it. A reader keeps the text it already holds until the recorded
// message replaces it; a reader joining after the resumption sees that draft
// only once it is recorded.
const draftSnapshotBytes = 256 << 10

// storedDrafts is the snapshot form of MessageDrafts: the drafts still being
// generated and the run state that keeps them going. Drafts refer to each
// other by key.
type storedDrafts struct {
	MessageID string         `json:"message_id,omitempty"`
	TurnID    string         `json:"turn_id,omitempty"`
	Open      string         `json:"open,omitempty"`
	Blocks    map[int]string `json:"blocks,omitempty"`
	Live      []storedDraft  `json:"live,omitempty"`
}

type storedDraft struct {
	Key    string `json:"key"`
	TurnID string `json:"turn_id,omitempty"`
	Text   string `json:"text,omitempty"`
	Runes  int    `json:"runes,omitempty"`
	Joined bool   `json:"joined,omitempty"`
	Untold bool   `json:"untold,omitempty"`
}

func (f MessageDrafts) MarshalJSON() ([]byte, error) {
	stored := storedDrafts{MessageID: f.messageID, TurnID: f.turnID}
	if f.open != nil {
		stored.Open = f.open.Key
	}
	budget := draftSnapshotBytes
	for _, draft := range f.live {
		kept := storedDraft{Key: draft.Key, TurnID: draft.TurnID, Runes: draft.runes, Joined: draft.joined, Untold: draft.untold}
		if text := draft.Text(); !kept.Untold && len(text) <= budget {
			kept.Text, budget = text, budget-len(text)
		} else {
			kept.Untold = true
		}
		stored.Live = append(stored.Live, kept)
	}
	for index, draft := range f.blocks {
		if !f.isLive(draft) {
			continue
		}
		if stored.Blocks == nil {
			stored.Blocks = map[int]string{}
		}
		stored.Blocks[index] = draft.Key
	}
	raw, err := json.Marshal(stored)
	return raw, oops.Wrap(err)
}

func (f *MessageDrafts) UnmarshalJSON(raw []byte) error {
	var stored storedDrafts
	if err := json.Unmarshal(raw, &stored); err != nil {
		return oops.Wrap(err)
	}
	f.reset(stored.MessageID)
	f.turnID = stored.TurnID
	byKey := map[string]*MessageDraft{}
	for _, kept := range stored.Live {
		draft := &MessageDraft{Key: kept.Key, TurnID: kept.TurnID, runes: kept.Runes, joined: kept.Joined, untold: kept.Untold}
		draft.text.WriteString(kept.Text)
		byKey[draft.Key] = draft
		f.live = append(f.live, draft)
	}
	f.open = byKey[stored.Open]
	// Blocks of recorded drafts are not kept: their deltas stay ignored.
	for index, key := range stored.Blocks {
		if draft, ok := byKey[key]; ok {
			f.blocks[index] = draft
		}
	}
	return nil
}
