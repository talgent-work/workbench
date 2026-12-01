import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import type { MessageHistoryCursor, WorkStateFrame } from "@talgent/contracts/streamgateway/public/v1/streamgateway_pb";
import { ContentBlockType, UnifiedMessageKind, type ResultStatus, type UnifiedMessage } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";
import { useWorkStreamSource } from "../lib/work-stream-source";
import { echoedInputId, WorkConversation } from "../lib/work-conversation";
import { MessageDrafts } from "../lib/work-message-drafts";
import { compareMessageCursor, useWorkStream } from "./use-work-stream";
import { notifyWorkNotice } from "../lib/work-notices";

interface TurnAnchor { id: string; turnId: string; title: string; timestamp: NonNullable<UnifiedMessage["timestamp"]> }
function turnAnchor(message: UnifiedMessage): TurnAnchor[] {
  if (message.kind !== UnifiedMessageKind.USER || message.agent !== "" || !message.turnId || !message.timestamp || message.payload.case !== "message") return [];
  const title = message.payload.value.content.filter(block => block.type === ContentBlockType.TEXT).map(block => block.text.slice(0, 160)).join("\n\n").slice(0, 160) || "Image attachment";
  return [{ id: message.id, turnId: message.turnId, timestamp: message.timestamp, title }];
}
const cursorFor = (anchor: { id: string; timestamp: TurnAnchor["timestamp"] }): MessageHistoryCursor => ({ $typeName: "streamgateway.public.v1.MessageHistoryCursor", id: anchor.id, timestamp: anchor.timestamp });

/** Input this reader sent during a Turn that the conversation has not
 * recorded yet; it shows as a dashed bubble until its echo arrives. */
export interface LocalInput { id: string; text: string }

/** A live event the owner is told of once: their Steer read by the agent, or
 * a Turn ending. */
export type ConversationEvent = { kind: "steer-read" } | { kind: "turn-ended"; status: ResultStatus };

export function useWorkConversation(workId: string | undefined, onWorkState?: (state: WorkStateFrame) => void, onReconnect?: () => void, onActivity?: () => void, onAccessWithdrawn?: () => void, onEvent?: (event: ConversationEvent) => void) {
  const streamClient = useWorkStreamSource();
  const [navigation, setNavigation] = useState<{ workId?: string; generation: number; before?: MessageHistoryCursor; from?: MessageHistoryCursor }>({ workId, generation: 0 });
  const generation = navigation.workId === workId ? navigation.generation : 0;
  const before = navigation.workId === workId ? navigation.before : undefined;
  const from = navigation.workId === workId ? navigation.from : undefined;
  const browsingHistory = Boolean(before || from);
  const [liveAnchors, setLiveAnchors] = useState<{ workId?: string; users: TurnAnchor[] }>({ workId, users: [] });
  // Index only user messages, independently of the bounded transcript window.
  // Retain titles/cursors, never image bodies or the original query response.
  const index = useInfiniteQuery({
    queryKey: ["work-turn-index", workId], enabled: Boolean(workId),
    initialPageParam: undefined as MessageHistoryCursor | undefined,
    queryFn: async ({ pageParam, signal }) => {
      const page = await streamClient.listMessagesBySession({ agentWorkId: workId!, agent: "", kinds: [UnifiedMessageKind.USER], limit: 100, before: pageParam }, { signal });
      return { users: page.messages.flatMap(turnAnchor), next: page.hasMore ? page.nextBefore : undefined };
    },
    getNextPageParam: page => page.next,
    maxPages: 5, retry: false, gcTime: 0, staleTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  // The anchor is the newest local bubble until a later user message arrives.
  const [local, setLocal] = useState<{ workId?: string; inputs: LocalInput[]; anchor?: { id: string; after?: string } }>({ workId, inputs: [] });
  // How far this browser's clock is ahead of the server's message times, from
  // the freshest live delivery: a displayed clock counts in local time.
  const [clock, setClock] = useState<{ workId?: string; offset: number }>();
  const localIds = useRef(new Map<string, Set<string>>());
  const sentIds = () => {
    const key = workId ?? "";
    if (!localIds.current.has(key)) localIds.current.set(key, new Set());
    return localIds.current.get(key)!;
  };
  const liveTail = useMemo(() => new WorkConversation(workId ?? "", 100, 2 * 1024 * 1024), [workId]);
  // Returning to latest deliberately replaces the retained history window.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const conversation = useMemo(() => new WorkConversation(workId ?? ""), [workId, generation]);
  // Replay bursts update the bounded window immediately, but notify React at
  // most once per frame instead of rendering the transcript for each item.
  const subscribe = useCallback((listener: () => void) => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const unsubscribe = conversation.subscribe(() => {
      timer ??= setTimeout(() => { timer = undefined; listener(); }, 16);
    });
    return () => { clearTimeout(timer); unsubscribe(); };
  }, [conversation]);
  const snapshot = useSyncExternalStore(subscribe, conversation.getSnapshot);
  const messageDrafts = useMemo(() => new MessageDrafts(workId ?? ""), [workId]);
  // A draft grows by many small frames: render it at most once per frame.
  const subscribeDrafts = useCallback((listener: () => void) => {
    let frame = 0;
    const unsubscribe = messageDrafts.subscribe(() => {
      frame ||= requestAnimationFrame(() => { frame = 0; listener(); });
    });
    return () => { cancelAnimationFrame(frame); unsubscribe(); };
  }, [messageDrafts]);
  const drafts = useSyncExternalStore(subscribeDrafts, messageDrafts.getSnapshot);
  const [arrival, setArrival] = useState<WorkConversation | null>(null);
  const history = useQuery({
    queryKey: ["work-conversation", workId, generation, before?.timestamp?.seconds.toString(), before?.timestamp?.nanos, before?.id, from?.timestamp?.seconds.toString(), from?.timestamp?.nanos, from?.id],
    enabled: Boolean(workId),
    queryFn: async ({ signal }) => {
      const page = await streamClient.listMessagesBySession({ agentWorkId: workId!, agent: "", includeUnattributedErrors: true, limit: 100, before, from }, { signal });
      // Apply the same byte ceiling before retaining the query response too.
      const window = new WorkConversation(workId!, 100);
      window.add(page.messages, from ? "older" : "history");
      const retained = window.getSnapshot();
      return { ...page, messages: retained.turns.flatMap(turn => turn.messages), hasMore: page.hasMore || retained.olderEvicted };
    },
    retry: false, gcTime: 0, staleTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  useEffect(() => {
    // Live delivery can precede visibility in stored history. Reuse the bounded
    // tail on a window reset rather than losing those messages during that gap.
    if (from) return;
    conversation.add(liveTail.getSnapshot().turns.flatMap(turn => turn.messages), "replay");
  // A forward cursor changes within the same window; seed only on reset.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conversation, liveTail]);
  useEffect(() => {
    if (history.data) conversation.add(history.data.messages, before ? "older" : "history");
  }, [conversation, history.data, before]);
  const navigationTurns = useMemo(() => {
    const users = [...(index.data?.pages.flatMap(page => page.users) ?? []), ...(liveAnchors.workId === workId ? liveAnchors.users : []), ...snapshot.turns.flatMap(turn => turn.messages.flatMap(turnAnchor))];
    users.sort((a, b) => compareMessageCursor(a.timestamp, a.id, b.timestamp, b.id));
    const turns = new Map<string, TurnAnchor>();
    for (const user of users) if (!turns.has(user.turnId)) turns.set(user.turnId, user);
    return [...turns.values()];
  }, [index.data, liveAnchors, workId, snapshot.turns]);
  const live = useWorkStream({
    workId, includeUnattributedErrors: true, onAccessWithdrawn,
    onWorkState: state => {
      // Drafts live only while a Turn runs: a process that ended mid-reply
      // leaves no fragment behind.
      if (state.state && state.state !== "working") messageDrafts.clear();
      onWorkState?.(state);
    },
    onDiagnostic: diagnostic => { if (workId) notifyWorkNotice(workId, diagnostic); },
    onMessageDraft: frame => messageDrafts.apply(frame),
    onMessage: message => {
      if ([UnifiedMessageKind.USER, UnifiedMessageKind.RESULT, UnifiedMessageKind.PERMISSION, UnifiedMessageKind.INTERACTION, UnifiedMessageKind.ERROR].includes(message.kind)) onActivity?.();
      const anchors = turnAnchor(message);
      if (anchors.length) setLiveAnchors(current => ({ workId, users: [...(current.workId === workId ? current.users.filter(user => user.id !== message.id) : []), ...anchors].slice(-100) }));
      if (message.timestamp) {
        const offset = Date.now() - timestampDate(message.timestamp).getTime();
        // A message delivered over a minute after it was made is a replay, not a clock reading.
        if (offset < 60_000) setClock(current => current !== undefined && current.workId === workId && current.offset <= offset ? current : { workId, offset });
      }
      const inputId = echoedInputId(message);
      const echo = Boolean(inputId) && sentIds().has(inputId);
      if (echo) {
        sentIds().delete(inputId);
        // Input recorded inside a Turn that already shows work is a Steer.
        if (conversation.getSnapshot().turns.some(turn => turn.turnId === message.turnId)) onEvent?.({ kind: "steer-read" });
      }
      if (message.payload.case === "result" && message.agent === "" && message.agentWorkId === workId && !conversation.has(message.id)) onEvent?.({ kind: "turn-ended", status: message.payload.value.status });
      liveTail.add([message], "live");
      // The recorded message replaces its draft within this same delivery,
      // so no render shows both or neither.
      messageDrafts.settle(message);
      if (message.payload.case === "result" && message.agent === "") messageDrafts.endTurn(message.turnId);
      // While reading older pages, keep the reading window intact. Returning to
      // latest combines authoritative history with the bounded recent tail.
      if (browsingHistory && !conversation.has(message.id)) {
        if (message.kind === UnifiedMessageKind.USER) setNavigation({ workId, generation });
        else { setArrival(conversation); return; }
      }
      conversation.add([message], echo ? "echo" : "live");
    },
    // The stream listens again: history read now covers what the gap held.
    onReconnect: () => { messageDrafts.clear(); if (!browsingHistory) void history.refetch(); void index.refetch(); onReconnect?.(); },
  });
  const hasMore = Boolean(from || history.data?.hasMore || snapshot.olderEvicted);
  // An echo read from history, after a reconnect, also settles its bubble.
  const recorded = useMemo(() => new Set(snapshot.turns.flatMap(turn => turn.messages.map(echoedInputId).filter(Boolean))), [snapshot.turns]);
  const localInputs = local.workId === workId ? local.inputs.filter(input => !recorded.has(input.id)) : [];
  const anchor = local.workId === workId ? local.anchor : undefined;
  return {
    ...snapshot,
    // The anchor outlives its bubble, so the echo keeps the view where it is.
    newUserId: anchor && anchor.after === snapshot.newUserId ? anchor.id : snapshot.newUserId,
    localInputs,
    /** The running Turn's Message Drafts. */
    drafts,
    /** Milliseconds to add to a message time to read it on this browser's clock. */
    clockOffset: clock !== undefined && clock.workId === workId ? clock.offset : 0,
    /** Shows input sent during a Turn at once, before the Harness reads it. */
    addLocalInput: (input: LocalInput) => {
      sentIds().add(input.id);
      setLocal(current => {
        const inputs = current.workId === workId ? current.inputs : [];
        return { workId, inputs: inputs.some(item => item.id === input.id) ? inputs : [...inputs, input], anchor: { id: `local-${input.id}`, after: conversation.getSnapshot().newUserId } };
      });
    },
    /** Removes a local bubble whose input was not accepted. */
    dropLocalInput: (id: string) => {
      sentIds().delete(id);
      setLocal(current => current.workId === workId ? { ...current, inputs: current.inputs.filter(input => input.id !== id) } : current);
    },
    loading: history.isFetching, error: history.isError, hasMore,
    navigationTurns, indexLoading: index.isFetching, indexError: index.isError, hasOlderTurns: Boolean(index.hasNextPage),
    loadOlderTurns: () => { if (!index.isFetching) void index.fetchNextPage(); },
    retryIndex: () => { void index.refetch(); },
    browsingHistory, hasNewer: arrival === conversation,
    retry: () => { void history.refetch(); },
    // Live updates stopped after repeated failures; reconnect resumes them.
    liveDisconnected: live.status === "disconnected", reconnectLive: live.reconnect,
    loadOlder: () => {
      const oldest = conversation.getOldest();
      if (!workId || history.isFetching || !hasMore || !oldest?.timestamp) return;
      setNavigation({ workId, generation, before: { $typeName: "streamgateway.public.v1.MessageHistoryCursor", timestamp: oldest.timestamp, id: oldest.id } });
    },
    hasLaterMessages: browsingHistory && (Boolean(before) || Boolean(history.data?.hasMore)),
    loadNewer: () => {
      const newest = conversation.getNewest();
      if (!workId || history.isFetching || !newest?.timestamp) return;
      setNavigation({ workId, generation, from: cursorFor({ id: newest.id, timestamp: newest.timestamp }) });
    },
    showTurn: (anchor: TurnAnchor) => setNavigation({ workId, generation: generation + 1, from: cursorFor(anchor) }),
    showLatest: () => setNavigation({ workId, generation: generation + 1 }),
  };
}
