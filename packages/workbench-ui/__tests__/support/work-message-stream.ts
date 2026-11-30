import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { ContentBlockType, UnifiedMessageSchema, type UnifiedMessage, type UnifiedMessageKind } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";
import { MessageDraftFrameSchema, WorkStateFrameSchema } from "@talgent/contracts/streamgateway/public/v1/streamgateway_pb";
import type { Mock } from "vitest";

type Frame = { payload: { case: string; value: unknown } };

// A Work's live stream for conversation tests: the watch mock yields each
// frame delivered, in order, across reconnections. Ending a stream makes the
// reader reconnect; frames delivered meanwhile wait for the next stream.
export function liveFeed(watch: Mock) {
  const queue: (Frame | null)[] = [];
  let wake: (() => void) | undefined;
  watch.mockImplementation(async function* (_request: unknown, { signal }: { signal: AbortSignal }) {
    while (!signal.aborted) {
      if (!queue.length) {
        await new Promise<void>(resolve => {
          wake = resolve;
          signal.addEventListener("abort", () => resolve(), { once: true });
        });
        continue;
      }
      const frame = queue.shift()!;
      if (!frame) return;
      yield frame;
    }
  });
  const push = (frame: Frame | null) => { queue.push(frame); wake?.(); };
  return {
    message: (message: UnifiedMessage) => push({ payload: { case: "message", value: message } }),
    /** Part of a Message Draft of the Work's Turn, as the stream tells it. */
    draft: (draftKey: string, offset: number, text: string, turnId = "turn") => push({ payload: { case: "messageDraft", value: create(MessageDraftFrameSchema, { agentWorkId: "work", turnId, draftKey, offset, text }) } }),
    /** The Work's state, as the stream tells it when it changes. */
    state: (state: string) => push({ payload: { case: "workState", value: create(WorkStateFrameSchema, { agentWorkId: "work", state }) } }),
    /** Ends the current stream, as a dropped connection does. */
    end: () => push(null),
  };
}

// A Work's live message stream: the returned function delivers one message.
export function streamFeed(watch: Mock) {
  return liveFeed(watch).message;
}

/** A root message of the Work holding one text block. */
export function textMessage(id: string, turnId: string, kind: UnifiedMessageKind, text: string) {
  return create(UnifiedMessageSchema, { id, turnId, kind, agentWorkId: "work", agent: "", timestamp: timestampFromDate(new Date(1700000000000)), payload: { case: "message", value: { content: [{ type: ContentBlockType.TEXT, text }] } } });
}
