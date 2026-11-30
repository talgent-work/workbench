package query

import "testing"

// A Message Draft is the root Agent's assistant text of its turn, so a
// reader's Agent, kind and turn filters keep or drop it as they would its
// recorded message. Drafts and messages travel in separate reader queues, so
// the scope is checked directly rather than by arrival order.
func TestMessageDraftsFollowTheReadersFilters(t *testing.T) {
	root, sub := "", "sub"
	const assistant, result = "UNIFIED_MESSAGE_KIND_ASSISTANT", "UNIFIED_MESSAGE_KIND_RESULT"
	for _, tc := range []struct {
		name    string
		request WatchStreamRequest
		draft   MessageDraft
		want    bool
	}{
		{"no filter", WatchStreamRequest{}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"another Work", WatchStreamRequest{}, MessageDraft{AgentWorkID: "w2", TurnID: "t1"}, false},
		{"root Agent", WatchStreamRequest{Agent: &root}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"a SubAgent", WatchStreamRequest{Agent: &sub}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
		{"unattributed errors keep the Agent filter", WatchStreamRequest{Agent: &sub, IncludeUnattributedErrors: true}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
		{"assistant kind", WatchStreamRequest{Kinds: []string{assistant}}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"another kind", WatchStreamRequest{Kinds: []string{result}}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
		{"same turn", WatchStreamRequest{TurnIDs: []string{"t1"}}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, true},
		{"another turn", WatchStreamRequest{TurnIDs: []string{"t2"}}, MessageDraft{AgentWorkID: "w1", TurnID: "t1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.request.AgentWorkID = "w1"
			tc.draft.DraftKey = "msg_1:0"
			if got := newMessageScope(tc.request).admits(&MessageDraftPayload{Frame: &tc.draft}); got != tc.want {
				t.Fatalf("admits = %v, want %v", got, tc.want)
			}
		})
	}
}
