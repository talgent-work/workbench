import { useId, useState } from "react";
import { Button } from "@heroui/react";
import { Check, ChevronDown, FilePenLine, FilePlus2, FileSearch, Globe, LoaderCircle, Search, Terminal, Wrench, X } from "lucide-react";
import { ContentBlockType, MessageDetailFormat, UnifiedMessageKind, type UnifiedMessage } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";
import { Markdown } from "../markdown";
import { ToolMessageDetail } from "./tool-message-detail";
import { ToolReadingContent } from "./tool-reading-content";
import { WorkQuestionRecord } from "./work-question-record";
import type { MessageDraft } from "../../lib/work-message-drafts";
import { duration, secondsBetween, toolGroupSummary, toolKind, toolVerb } from "../../lib/work-tool-activity";

export interface ToolPreview {
  workId: string;
  toolCallId: string;
  title: string;
}

export type OpenTool = (tool: ToolPreview, trigger: HTMLElement) => void;

interface ProcessProps {
  messages: readonly UnifiedMessage[];
  /** Assistant text still being generated, after everything recorded. */
  drafts?: readonly MessageDraft[];
  /** The segment is the running end of the current Turn. */
  running: boolean;
  detailId: string | null;
  onDetail: (id: string | null) => void;
  onOpenTool: OpenTool;
}

/** A segment's process: assistant updates and tool calls in arrival order,
 * consecutive tool calls sharing one collapsed group. */
export function Process({ messages, drafts = [], running, detailId, onDetail, onOpenTool }: ProcessProps) {
  const observations = new Map(messages.flatMap(message => message.payload.case === "observation" ? [[message.payload.value.toolCallId, message] as const] : []));
  const actionIds = new Set(messages.flatMap(message => message.payload.case === "action" ? [message.payload.value.toolCallId] : []));
  const questions = new Map(messages.flatMap(message => message.payload.case === "interaction" ? [[message.payload.value.toolCallId, message] as const] : []));
  const questionActions = new Map(messages.flatMap(message => message.payload.case === "action" && questions.has(message.payload.value.toolCallId) ? [[message.payload.value.toolCallId, message] as const] : []));
  const shownQuestions = new Set<string>();
  const entries: (UnifiedMessage | UnifiedMessage[])[] = [];
  for (const message of messages) {
    if (message.payload.case === "permission") continue;
    const toolCallId = message.payload.case === "action" || message.payload.case === "observation" || message.payload.case === "interaction" ? message.payload.value.toolCallId : undefined;
    const question = toolCallId ? questions.get(toolCallId) : undefined;
    if (question) {
      if (!shownQuestions.has(toolCallId!)) { entries.push(question); shownQuestions.add(toolCallId!); }
      continue;
    }
    if (message.payload.case === "observation" && actionIds.has(message.payload.value.toolCallId)) continue;
    if (message.payload.case === "action" || message.payload.case === "observation") {
      const last = entries.at(-1);
      if (Array.isArray(last)) last.push(message); else entries.push([message]);
    } else entries.push(message);
  }
  return <>{entries.map((entry, index) => Array.isArray(entry)
    ? <ToolGroup key={entry[0].id} calls={entry} observations={observations} open={running && !drafts.length && index === entries.length - 1} running={running} detailId={detailId} onDetail={onDetail} onOpenTool={onOpenTool} />
    : entry.payload.case === "interaction"
      ? <WorkQuestionRecord key={entry.payload.value.interactionId} message={entry} action={questionActions.get(entry.payload.value.toolCallId)} output={observations.get(entry.payload.value.toolCallId)} open={detailId === entry.id} onToggle={() => onDetail(detailId === entry.id ? null : entry.id)} />
      : <ProcessMessage key={entry.id} message={entry} detailId={detailId} onDetail={onDetail} />)}
    {/* A Message Draft reads as the assistant update it becomes; only the recorded message is announced. */}
    {drafts.map(draft => <div key={draft.key} className="wm-assistant" data-draft-key={draft.key}><Markdown streaming>{draft.text}</Markdown></div>)}
  </>;
}

/** A group still open at the running end reads "Using tools", animated as the
 * Turn's live activity; once what follows closes it, its title changes once,
 * to a count of each kind. */
function ToolGroup({ calls, observations, open: active, running, detailId, onDetail, onOpenTool }: {
  calls: UnifiedMessage[]; observations: Map<string, UnifiedMessage>; open: boolean; running: boolean;
  detailId: string | null; onDetail: (id: string | null) => void; onOpenTool: OpenTool;
}) {
  const [open, setOpen] = useState(false);
  const contentId = useId();
  const summary = toolGroupSummary(calls.map(message => {
    const action = message.payload.case === "action" ? message.payload.value : undefined;
    const output = action ? observations.get(action.toolCallId) : message;
    return { toolName: action?.toolName ?? "Tool output", failed: output?.payload.case === "observation" && output.payload.value.isError };
  }));
  return <div className="wm-tool-group">
    <Button variant="ghost" className="wm-tool-summary" aria-expanded={open} aria-controls={contentId} onPress={() => setOpen(!open)}>{active ? <span className="wm-thinking">Using tools</span> : <span>{summary}</span>}<ChevronDown size={14} aria-hidden="true" /></Button>
    {open && <ul className="wm-tool-rows" id={contentId}>{calls.map(message => <ToolRow key={message.id} message={message} observations={observations} running={running} detailId={detailId} onDetail={onDetail} onOpenTool={onOpenTool} />)}</ul>}
  </div>;
}

const icons = { read: FileSearch, search: Search, web: Globe, edit: FilePenLine, create: FilePlus2, run: Terminal, other: Wrench };

/** One call: an icon, a verb and its target, fixed once shown. Only the mark
 * at its end changes, from a spinner to the call's duration or Failed. */
function ToolRow({ message, observations, running, detailId, onDetail, onOpenTool }: {
  message: UnifiedMessage; observations: Map<string, UnifiedMessage>; running: boolean;
  detailId: string | null; onDetail: (id: string | null) => void; onOpenTool: OpenTool;
}) {
  const action = message.payload.case === "action" ? message.payload.value : undefined;
  const output = action ? observations.get(action.toolCallId) : message;
  const name = action?.toolName ?? "Tool output";
  const verb = action ? toolVerb(name) : name;
  const title = action?.summary ? `${verb} ${action.summary}` : verb;
  const Icon = icons[toolKind(name)];
  const preview = action && /^(Read|Write|Edit)$/.test(name);
  const detail = output?.detailFormat ? output : message.detailFormat ? message : undefined;
  const failed = output?.payload.case === "observation" && output.payload.value.isError;
  const seconds = action && output ? secondsBetween(message, output) : undefined;
  // A failed call's output opens beneath it; any other output opens on request.
  const inline = !preview && detail && (failed ? detailId !== message.id : detailId === message.id);
  return <li id={`wm-message-${message.id}`} data-message-id={message.id} className="wm-tool-row" data-failed={failed || undefined}>
    <Button variant="ghost" className="wm-activity" aria-expanded={preview ? undefined : Boolean(inline)} isDisabled={!preview && !detail} onPress={event => {
      if (preview && event.target instanceof HTMLElement) onOpenTool({ workId: message.agentWorkId, toolCallId: action.toolCallId, title }, event.target);
      else if (detail) onDetail(detailId === message.id ? null : message.id);
    }}><Icon size={16} strokeWidth={1.6} aria-hidden="true" /><span className="wm-tool-text" title={title}>{verb}{action?.summary && <> <code>{action.summary}</code></>}</span></Button>
    <span className="wm-tool-state">{failed ? <><X size={13} aria-hidden="true" />Failed</>
      : output ? <><Check size={13} aria-hidden="true" />{seconds === undefined ? "Done" : duration(seconds)}</>
        : running ? <><LoaderCircle size={13} className="wm-spin" aria-hidden="true" /><span className="sr-only">Running</span></> : null}</span>
    {inline && <div className="wm-tool-output">{action ? <ToolReadingContent tool={{ workId: message.agentWorkId, toolCallId: action.toolCallId, title }} /> : <ToolMessageDetail workId={message.agentWorkId} messageId={detail.id} />}</div>}
  </li>;
}

export function ProcessMessage({ message, detailId, onDetail }: { message: UnifiedMessage; detailId: string | null; onDetail: (id: string | null) => void }) {
  const payload = message.payload;
  let text = "";
  if (payload.case === "message") text = messageText(message);
  else if (payload.case === "error") text = payload.value.message || payload.value.code;
  if (!text) return null;
  // The Harness's own note, such as an interruption marker, reads as it was
  // written and as part of the work, never as a person's input.
  if (message.kind === UnifiedMessageKind.HARNESS_NOTE) return <p id={`wm-message-${message.id}`} data-message-id={message.id} className="wm-note">{text}</p>;
  return <div id={`wm-message-${message.id}`} data-message-id={message.id} className={payload.case === "error" ? "wm-error" : "wm-assistant"}>
    <Markdown>{text}</Markdown>
    {payload.case === "error" && message.detailFormat !== MessageDetailFormat.UNSPECIFIED && <><Button variant="ghost" size="sm" aria-expanded={detailId === message.id} onPress={() => onDetail(detailId === message.id ? null : message.id)}>Error details</Button>{detailId === message.id && <ToolMessageDetail workId={message.agentWorkId} messageId={message.id} />}</>}
  </div>;
}

function messageText(message: UnifiedMessage) {
  return message.payload.case === "message" ? message.payload.value.content.filter(block => block.type === ContentBlockType.TEXT).map(block => block.text).filter(Boolean).join("\n\n") : "";
}
