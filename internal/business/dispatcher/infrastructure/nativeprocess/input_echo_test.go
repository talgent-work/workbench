package nativeprocess_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	dispatcherpublicv1 "github.com/talgent-work/contracts/gen/go/dispatcher/public/v1"
	"github.com/talgent-work/workbench/internal/business/dispatcher/infrastructure/nativeprocess"
)

// Captured from Claude Code 2.1.323 (the sandbox's Harness) in the headless
// stream-json mode the Harness runs in: an input asks for a Bash call that
// needs permission, a second input is written while the request is pending,
// and the call is allowed. The second input's ID is not a UUID: the Harness
// echoes whatever ID an input was written with.
func readEchoCapture(t *testing.T) []json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile("testdata/input_echo_permission_claude_2_1_323.json")
	require.NoError(t, err)
	var frames []json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &frames))
	return frames
}

func TestEchoedInputsNameTheInputIDTheyWereWrittenWith(t *testing.T) {
	state := nativeprocess.MessageProjection{}
	var inputs []string
	for _, frame := range readEchoCapture(t) {
		for _, message := range projectFrame(t, &state, string(frame)) {
			if message.Kind == dispatcherpublicv1.UnifiedMessageKind_UNIFIED_MESSAGE_KIND_USER {
				inputs = append(inputs, message.GetMessage().GetInputId())
			}
			if message.Kind == dispatcherpublicv1.UnifiedMessageKind_UNIFIED_MESSAGE_KIND_ASSISTANT {
				require.Empty(t, message.GetMessage().GetInputId(), "only a user input names an input")
			}
		}
	}
	require.Equal(t, []string{"0b6f3c1e-1111-4a5b-9c2d-000000000001", "steer-input-not-a-uuid"}, inputs)
}

func TestPermissionRequestListsOnlyTheRulesTheHarnessSuggests(t *testing.T) {
	var request *nativeprocess.Message
	for _, frame := range readEchoCapture(t) {
		var message nativeprocess.Message
		require.NoError(t, json.Unmarshal(frame, &message))
		if message.Type == "control_request" {
			request = &message
		}
	}
	require.NotNil(t, request)
	// The capture also suggests a working directory and a permission mode;
	// neither is a rule.
	require.Len(t, request.Request.PermissionSuggestions, 3)
	require.Equal(t, []nativeprocess.PermissionRule{{ToolName: "Bash", RuleContent: "mkdir probe-dir *"}}, nativeprocess.SuggestedRules(request.Request.PermissionSuggestions))
}

func TestSuggestedRulesSkipDenialsRepeatsAndUnreadableSuggestions(t *testing.T) {
	suggestions := []json.RawMessage{
		json.RawMessage(`{"type":"addRules","behavior":"deny","destination":"session","rules":[{"toolName":"Bash","ruleContent":"rm *"}]}`),
		json.RawMessage(`{"type":"addRules","behavior":"allow","destination":"userSettings","rules":[{"toolName":"Read"},{"toolName":"Bash","ruleContent":"npm test"}]}`),
		json.RawMessage(`{"type":"replaceRules","behavior":"allow","destination":"session","rules":[{"toolName":"Bash","ruleContent":"npm test"},{"ruleContent":"no tool"}]}`),
		json.RawMessage(`not json`),
	}
	require.Equal(t, []nativeprocess.PermissionRule{{ToolName: "Read"}, {ToolName: "Bash", RuleContent: "npm test"}}, nativeprocess.SuggestedRules(suggestions))
	require.Empty(t, nativeprocess.SuggestedRules(nil))
}
