import type { UnifiedMessage } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";
import type { MessageDraftFrame } from "@talgent/contracts/streamgateway/public/v1/streamgateway_pb";

/** The root Agent's assistant text still being generated, told live and never
 * stored. The recorded message carrying the same key replaces it. */
export interface MessageDraft {
  key: string;
  text: string;
}

export interface MessageDraftsSnapshot {
  /** The Turn the drafts belong to; only one Turn runs at a time. */
  turnId: string;
  drafts: readonly MessageDraft[];
}

// A Turn keeps few drafts at once: each is replaced by its recorded message,
// and one a retried model request abandoned waits only for the Turn's end.
const draftLimit = 32;
const settledLimit = 256;
const endedLimit = 16;

/** The Message Drafts a reader holds for a Work's running Turn. Frames travel
 * without delivery guarantees: a frame at offset 0 holds the whole text so far,
 * any other continues the text only where the reader's text ends, and a reader
 * that missed one waits for the next offset-0 frame. A draft the Harness
 * abandoned ends with an empty offset-0 frame and leaves nothing behind. */
export class MessageDrafts {
  private turnId = "";
  private drafts = new Map<string, MessageDraft & { length: number }>();
  // Recorded drafts and ended Turns: their late frames are discarded. Both
  // outlive a change of Turn, since a recorded message may arrive before the
  // reader saw any frame of its Turn.
  private settled = new Set<string>();
  private ended = new Set<string>();
  private snapshot: MessageDraftsSnapshot = { turnId: "", drafts: [] };
  private listeners = new Set<() => void>();

  constructor(private workId: string) {}
  getSnapshot = () => this.snapshot;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };

  apply(frame: MessageDraftFrame) {
    if (frame.agentWorkId !== this.workId || !frame.draftKey || !frame.turnId || this.ended.has(frame.turnId)) return;
    // A frame of another Turn means the drafts held belong to a finished one.
    if (frame.turnId !== this.turnId) this.reset(frame.turnId);
    if (this.settled.has(frame.draftKey)) return;
    // An empty whole text discards the draft, as when its model request was retried.
    if (frame.offset === 0 && !frame.text) {
      if (this.drafts.delete(frame.draftKey)) this.publish();
      return;
    }
    const current = this.drafts.get(frame.draftKey);
    const length = codePoints(frame.text);
    if (frame.offset === 0) this.drafts.set(frame.draftKey, { key: frame.draftKey, text: frame.text, length });
    else if (current?.length === frame.offset) this.drafts.set(frame.draftKey, { key: frame.draftKey, text: current.text + frame.text, length: current.length + length });
    else return;
    while (this.drafts.size > draftLimit) this.drafts.delete(this.drafts.keys().next().value!);
    this.publish();
  }

  /** A recorded message replaces the draft it names; later frames for it are discarded. */
  settle(message: UnifiedMessage) {
    const key = message.payload.case === "message" ? message.payload.value.draftKey : "";
    if (!key) return;
    remember(this.settled, key, settledLimit);
    if (this.drafts.delete(key)) this.publish();
  }

  /** A Turn's result ends its drafts: text it did not record is not shown. */
  endTurn(turnId: string) {
    if (!turnId) return;
    remember(this.ended, turnId, endedLimit);
    if (turnId === this.turnId) this.reset("");
  }

  /** Drops every draft: after a reconnect history holds what was recorded and
   * drafts resume from their next offset-0 frame; once the Work stops working
   * no message will replace them. */
  clear() {
    if (!this.drafts.size) return;
    this.drafts.clear();
    this.publish();
  }

  private reset(turnId: string) {
    const changed = this.drafts.size > 0;
    this.turnId = turnId;
    this.drafts.clear();
    if (changed) this.publish();
  }

  private publish() {
    this.snapshot = { turnId: this.turnId, drafts: [...this.drafts.values()].map(({ key, text }) => ({ key, text })) };
    this.listeners.forEach(listener => listener());
  }
}

function remember(set: Set<string>, value: string, limit: number) {
  set.delete(value);
  set.add(value);
  if (set.size > limit) set.delete(set.values().next().value!);
}

// Offsets count Unicode code points, not UTF-16 units.
function codePoints(text: string) {
  let count = 0;
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  for (const _ of text) count++;
  return count;
}
