import { timestampDate } from "@bufbuild/protobuf/wkt";
import type { PermissionRule, UnifiedMessage } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";

/** What a tool call does, as one fixed verb whatever its state, so a row
 * appended for a call is never rewritten when the call ends. */
export type ToolKind = "read" | "search" | "web" | "edit" | "create" | "run" | "other";

export function toolKind(toolName: string): ToolKind {
  if (toolName === "Read") return "read";
  if (/^(Grep|Glob)$/.test(toolName)) return "search";
  if (/^(WebSearch|WebFetch)$/.test(toolName)) return "web";
  if (/^(Edit|MultiEdit|NotebookEdit)$/.test(toolName)) return "edit";
  if (toolName === "Write") return "create";
  if (toolName === "Bash") return "run";
  return "other";
}

const verbs: Record<Exclude<ToolKind, "other">, string> = { read: "Read", search: "Search", web: "Search the web", edit: "Edit", create: "Create", run: "Run" };

/** The row's verb: Read, Search, Edit, Create or Run; any other tool by its name. */
export function toolVerb(toolName: string) {
  const kind = toolKind(toolName);
  return kind === "other" ? toolName : verbs[kind];
}

/** A settled group's title: a count of each kind of call in first-seen order,
 * failures included, such as "Read 2 files, searched code · 1 failed". */
export function toolGroupSummary(calls: readonly { toolName: string; failed: boolean }[]) {
  const counts = new Map<string, number>();
  for (const call of calls) {
    const kind = toolKind(call.toolName);
    const key = kind === "other" ? `other:${call.toolName}` : kind;
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  const files = (count: number) => count === 1 ? "a file" : `${count} files`;
  const parts = [...counts].map(([key, count]) => {
    switch (key) {
      case "read": return `read ${files(count)}`;
      case "search": return count === 1 ? "searched code" : `ran ${count} searches`;
      case "web": return "searched the web";
      case "edit": return `edited ${files(count)}`;
      case "create": return `created ${files(count)}`;
      case "run": return `ran ${count === 1 ? "a command" : `${count} commands`}`;
      default: return `used ${key.slice("other:".length)}${count > 1 ? ` ${count} times` : ""}`;
    }
  });
  const text = parts.join(", ");
  const failed = calls.filter(call => call.failed).length;
  return `${text.charAt(0).toUpperCase()}${text.slice(1)}${failed ? ` · ${failed} failed` : ""}`;
}

/** Counts the tool calls of a Turn's messages, its steps; a question to the
 * user is not one. */
export function countSteps(messages: readonly UnifiedMessage[]) {
  return messages.filter(message => message.payload.case === "action" && message.payload.value.toolName !== "AskUserQuestion").length;
}

/** Seconds between two messages' arrival, or undefined when either has no time. */
export function secondsBetween(from?: UnifiedMessage, to?: UnifiedMessage) {
  if (!from?.timestamp || !to?.timestamp) return undefined;
  return Math.max(0, Math.floor((timestampDate(to.timestamp).getTime() - timestampDate(from.timestamp).getTime()) / 1000));
}

export function duration(seconds: number) {
  return seconds >= 60 ? `${Math.floor(seconds / 60)}m ${seconds % 60}s` : `${seconds}s`;
}

/** A native permission rule as the Harness writes it: Bash(npm test), or the
 * tool alone when the rule matches every call. */
export function permissionRuleText(rule: Pick<PermissionRule, "toolName" | "ruleContent">) {
  return rule.ruleContent ? `${rule.toolName}(${rule.ruleContent})` : rule.toolName;
}
