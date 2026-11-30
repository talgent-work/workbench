package nativeprocess

import "encoding/json"

// PermissionRule is one native permission rule a permission request suggests
// remembering: a tool and, optionally, what the rule matches in its input.
type PermissionRule struct {
	ToolName, RuleContent string
}

// workLocalDestination is Claude Code's project-local settings file,
// .claude/settings.local.json under the Harness's working directory. That
// directory belongs to the Work, so a rule written there lasts through Stop,
// Resume and Restart and ends with the Work, while user settings follow the
// Harness state into every later Work of the same definition.
const workLocalDestination = "localSettings"

// permissionUpdate is the part of a native permission update this package reads.
type permissionUpdate struct {
	Type     string `json:"type"`
	Behavior string `json:"behavior"`
	Rules    []struct {
		ToolName    string `json:"toolName"`
		RuleContent string `json:"ruleContent"`
	} `json:"rules"`
}

// isRuleUpdate reports whether a native permission update changes rules;
// other updates, such as a permission mode or extra directories, do not.
func isRuleUpdate(kind string) bool {
	return kind == "addRules" || kind == "replaceRules" || kind == "removeRules"
}

// SuggestedRules lists the allow rules a permission request suggests, in the
// Harness's order and without repeats. Suggestions that are not allow rules,
// or that do not parse, are left out.
func SuggestedRules(suggestions []json.RawMessage) []PermissionRule {
	var rules []PermissionRule
	seen := map[PermissionRule]bool{}
	for _, raw := range suggestions {
		var update permissionUpdate
		if json.Unmarshal(raw, &update) != nil || (update.Type != "addRules" && update.Type != "replaceRules") || update.Behavior != "allow" {
			continue
		}
		for _, native := range update.Rules {
			rule := PermissionRule{ToolName: native.ToolName, RuleContent: native.RuleContent}
			if rule.ToolName == "" || seen[rule] {
				continue
			}
			seen[rule] = true
			rules = append(rules, rule)
		}
	}
	return rules
}

// workLocalPermissions returns the Harness's suggestions with every rule
// update written to the Work's project-local settings, whatever destination
// the Harness suggested. Other updates keep their own destination.
func workLocalPermissions(suggestions []json.RawMessage) ([]json.RawMessage, error) {
	updates := make([]json.RawMessage, 0, len(suggestions))
	for _, raw := range suggestions {
		var update map[string]json.RawMessage
		if err := json.Unmarshal(raw, &update); err != nil || update == nil {
			return nil, ErrProtocol
		}
		var kind string
		_ = json.Unmarshal(update["type"], &kind)
		if !isRuleUpdate(kind) {
			updates = append(updates, raw)
			continue
		}
		update["destination"] = json.RawMessage(`"` + workLocalDestination + `"`)
		data, err := json.Marshal(update)
		if err != nil {
			return nil, ErrProtocol
		}
		updates = append(updates, data)
	}
	return updates, nil
}
