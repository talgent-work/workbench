import { Fragment, memo, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Button, Tooltip } from "@heroui/react";
import { ArrowDown, Check, ChevronDown, Copy } from "lucide-react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { ContentBlockType, ResultStatus, UnifiedMessageKind, type UnifiedMessage } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";
import { Markdown } from "../markdown";
import { Process, ProcessMessage, type OpenTool } from "./work-process";
import type { LocalInput, useWorkConversation } from "../../hooks/use-work-conversation";
import { echoedInputId, type WorkTurn } from "../../lib/work-conversation";
import type { MessageDraft } from "../../lib/work-message-drafts";
import { useNow } from "../../lib/use-now";
import { countSteps, duration, secondsBetween } from "../../lib/work-tool-activity";
import "./work-message-flow.css";

type Conversation = ReturnType<typeof useWorkConversation>;

export function WorkMessageFlow({ conversation, currentTurnId, waiting, onOpenTool }: {
  conversation: Conversation; currentTurnId?: string; waiting: boolean; onOpenTool: OpenTool;
}) {
  const scroller = useRef<HTMLDivElement>(null);
  const follow = useRef(true);
  const hold = useRef(false);
  const anchored = useRef<string | undefined>(undefined);
  // The first visible message when a page was requested, kept at its current
  // place while the request runs, and the window it was taken from: the page
  // lands only in a later window, and the reader keeps any scrolling since.
  const scrollAnchor = useRef<{ id: string; top: number; turns: Conversation["turns"] } | null>(null);
  // Where the anchored local bubble last sat in the view: its echo takes that
  // place, however much of the work above it collapses.
  const bubbleTop = useRef<{ inputId: string; top: number } | null>(null);
  const lastTop = useRef(0);
  const touchY = useRef<number | null>(null);
  const frame = useRef(0);
  const [activeTurn, setActiveTurn] = useState("");
  // Away from the latest messages without browsing history pages.
  const [away, setAway] = useState(false);
  // Keep at most one inline output reader mounted across the whole window.
  const [detailId, setDetailId] = useState<string | null>(null);
  const navigationTurns = conversation.navigationTurns;
  const { drafts, turns, browsingHistory } = conversation;
  // A Turn a background task started has no recorded message when its reply
  // begins: its drafts show in a Turn of their own, after everything recorded.
  const draftTurn = useMemo<WorkTurn | undefined>(() => drafts.drafts.length && drafts.turnId && !browsingHistory && !turns.some(turn => turn.turnId === drafts.turnId)
    ? { key: `drafts-${drafts.turnId}`, turnId: drafts.turnId, messages: [] } : undefined, [drafts, turns, browsingHistory]);
  const navigation = useRef(navigationTurns);
  useEffect(() => { navigation.current = navigationTurns; });
  const pendingTurn = useRef<string | null>(null);
  // Locating the current turn reads every anchor's geometry: once a frame.
  const measure = useCallback((element: HTMLElement) => {
    if (frame.current) return;
    frame.current = requestAnimationFrame(() => {
      frame.current = 0;
      const line = element.getBoundingClientRect().top + element.clientHeight / 3 + 1;
      const users = navigation.current.map(user => document.getElementById(`wm-user-${user.id}`)).filter((user): user is HTMLElement => user !== null);
      setActiveTurn((users.filter(user => user.getBoundingClientRect().top <= line).at(-1) ?? users[0])?.id ?? "");
      // A view placed on purpose, at the user's new message or a chosen turn, is not away.
      setAway(!follow.current && !hold.current && element.scrollHeight - element.scrollTop - element.clientHeight > element.clientHeight / 3);
    });
  }, []);
  const recordBubble = useCallback((element: HTMLElement) => {
    const id = anchored.current?.startsWith("local-") ? anchored.current.slice("local-".length) : undefined;
    const bubble = id && document.getElementById(`wm-user-local-${id}`);
    if (bubble) bubbleTop.current = { inputId: id, top: bubble.getBoundingClientRect().top - element.getBoundingClientRect().top };
  }, []);
  const scrollToTurn = useCallback((id: string) => {
    const element = scroller.current, target = document.getElementById(`wm-user-${id}`);
    if (!element || !target) return false;
    follow.current = false; hold.current = true;
    target.querySelector<HTMLElement>("p")?.focus({ preventScroll: true });
    element.scrollTo({ top: element.scrollTop + target.getBoundingClientRect().top - element.getBoundingClientRect().top - 24, behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "instant" : "smooth" });
    setActiveTurn(target.id);
    return true;
  }, []);
  useLayoutEffect(() => {
    const element = scroller.current;
    if (!element) return;
    element.style.setProperty("--wm-viewport-height", `${element.clientHeight}px`);
    if (pendingTurn.current) {
      if (!conversation.loading && scrollToTurn(pendingTurn.current)) pendingTurn.current = null;
      return;
    }
    if (conversation.newUserId && anchored.current !== conversation.newUserId) {
      const target = document.getElementById(`wm-user-${conversation.newUserId}`);
      if (target) {
        follow.current = false; hold.current = true; anchored.current = conversation.newUserId;
        element.scrollTop += target.getBoundingClientRect().top - element.getBoundingClientRect().top - element.clientHeight / 3;
      }
    } else if (bubbleTop.current && !document.getElementById(`wm-user-local-${bubbleTop.current.inputId}`)) {
      const echo = element.querySelector<HTMLElement>(`[data-input-id="${CSS.escape(bubbleTop.current.inputId)}"]`);
      if (echo) element.scrollTop += echo.getBoundingClientRect().top - element.getBoundingClientRect().top - bubbleTop.current.top;
      bubbleTop.current = null;
    } else if (scrollAnchor.current && !conversation.loading && scrollAnchor.current.turns !== conversation.turns) {
      const target = document.getElementById(scrollAnchor.current.id);
      if (target) element.scrollTop += target.getBoundingClientRect().top - scrollAnchor.current.top;
      scrollAnchor.current = null;
    } else if (follow.current) element.scrollTop = element.scrollHeight;
    recordBubble(element);
    measure(element);
  }, [conversation.turns, conversation.localInputs, conversation.newUserId, conversation.loading, scrollToTurn, measure, recordBubble]);
  useEffect(() => {
    const element = scroller.current;
    if (!element) return;
    const dock = element.parentElement?.querySelector<HTMLElement>(".wi-dock");
    const content = element.firstElementChild;
    // Content can also grow after it renders (highlighted code, diagrams,
    // images) and the dock with a request card: a followed view stays at the end.
    const observer = new ResizeObserver(() => {
      element.style.setProperty("--wm-viewport-height", `${element.clientHeight}px`);
      element.parentElement?.style.setProperty("--wm-dock-height", `${dock?.offsetHeight ?? 0}px`);
      if (follow.current) element.scrollTop = element.scrollHeight;
    });
    observer.observe(element);
    if (dock) observer.observe(dock);
    if (content) observer.observe(content);
    return () => { observer.disconnect(); cancelAnimationFrame(frame.current); };
  }, []);
  // Reading upward, by any input, releases following at once: a message
  // arriving before the view has moved far must not pull the reader back.
  const leaveLatest = () => { hold.current = false; follow.current = false; };
  const loadPage = (direction: "older" | "newer") => {
    const element = scroller.current;
    if (!element || conversation.loading || !(direction === "older" ? conversation.hasMore : conversation.hasLaterMessages)) return;
    const top = element.getBoundingClientRect().top;
    const visible = [...element.querySelectorAll<HTMLElement>("[data-message-id]")].find(item => item.getBoundingClientRect().bottom > top);
    if (visible) scrollAnchor.current = { id: visible.id, top: visible.getBoundingClientRect().top, turns: conversation.turns };
    follow.current = false;
    if (direction === "older") conversation.loadOlder();
    else conversation.loadNewer();
  };
  return <>
    <div className="wm-scroll p-fill" ref={scroller} onWheel={event => { if (event.deltaY < 0) leaveLatest(); else hold.current = false; }}
      onTouchStart={event => { touchY.current = event.touches[0]?.clientY ?? null; }}
      onTouchMove={event => {
        const y = event.touches[0]?.clientY;
        if (y !== undefined && touchY.current !== null && y > touchY.current) leaveLatest(); else hold.current = false;
        touchY.current = y ?? null;
      }}
      onKeyDown={event => {
        if (["ArrowUp", "PageUp", "Home"].includes(event.key) || (event.key === " " && event.shiftKey)) leaveLatest();
        else if (["ArrowDown", "PageDown", "End", " "].includes(event.key)) hold.current = false;
      }} onScroll={event => {
    const element = event.currentTarget;
    const distance = element.scrollHeight - element.scrollTop - element.clientHeight;
    const upward = element.scrollTop < lastTop.current - 1;
    lastTop.current = element.scrollTop;
    // At the very end the view follows again; moving upward near it does not.
    follow.current = !hold.current && !conversation.browsingHistory && (distance <= 2 || (!upward && distance < 80));
    const anchor = scrollAnchor.current && document.getElementById(scrollAnchor.current.id);
    if (anchor) scrollAnchor.current!.top = anchor.getBoundingClientRect().top;
    recordBubble(element);
    measure(element);
    if (hold.current || conversation.error) return;
    if (element.scrollTop < 100) loadPage("older");
    else if (distance < 100) loadPage("newer");
  }}>
    <div className="wm-conversation">
      {conversation.loading && <p className="sr-only" role="status">Loading messages…</p>}
      {(draftTurn ? [...turns, draftTurn] : turns).map(turn => <TurnView key={turn.key} turn={turn} drafts={turn.turnId && turn.turnId === drafts.turnId ? drafts.drafts : undefined} active={Boolean(turn.turnId && turn.turnId === currentTurnId)} waiting={waiting} anchoredId={conversation.newUserId} clockOffset={conversation.clockOffset} detailId={detailId} onDetail={setDetailId} onOpenTool={onOpenTool} />)}
      {conversation.localInputs.length > 0 && <LocalInputs inputs={conversation.localInputs} anchoredId={conversation.newUserId} />}
    </div>
  </div>
    {(conversation.browsingHistory || away) && <Tooltip><Button className="wm-latest" size="sm" variant="secondary" isIconOnly aria-label={conversation.hasNewer ? "New messages · Back to latest" : "Back to latest"} onPress={() => {
      follow.current = true; hold.current = false; scrollAnchor.current = null; pendingTurn.current = null; setAway(false);
      // The latest messages are already in this window unless browsing history.
      if (conversation.browsingHistory) conversation.showLatest();
      else if (scroller.current) scroller.current.scrollTop = scroller.current.scrollHeight;
    }}><ArrowDown size={17} aria-hidden="true" /></Button><Tooltip.Content>{conversation.hasNewer ? "New messages · Back to latest" : "Back to latest"}</Tooltip.Content></Tooltip>}
    {(navigationTurns.length > 0 || conversation.indexError) && <nav className="wm-toc" aria-label="Conversation turns">
      {(conversation.hasOlderTurns || conversation.indexError) && <Button variant="ghost" className="wm-toc-item" isDisabled={conversation.indexLoading} aria-label={conversation.indexError ? "Retry turn navigation" : "Load earlier turns"} onPress={conversation.indexError ? conversation.retryIndex : conversation.loadOlderTurns}><span className="wm-toc-label">{conversation.indexError ? "Retry" : "Earlier turns"}</span><ChevronDown size={12} className="wm-chevron-open" /></Button>}
      {navigationTurns.map((user, index) => <Button key={user.id} variant="ghost" className="wm-toc-item" aria-label={`Turn ${index + 1}: ${user.title}`} aria-controls={`wm-user-${user.id}`} aria-current={activeTurn === `wm-user-${user.id}` ? "location" : undefined} onPress={() => {
        scrollAnchor.current = null;
        if (scrollToTurn(user.id)) { pendingTurn.current = null; return; }
        follow.current = false; hold.current = true; pendingTurn.current = user.id;
        conversation.showTurn(user);
      }}><span className="wm-toc-label"><span className="wm-toc-number">{index + 1}</span>{user.title}</span><span className="wm-toc-mark" aria-hidden="true" /></Button>)}
    </nav>}
  </>;
}

const TurnView = memo(function TurnView({ turn, drafts = [], active, waiting, anchoredId, clockOffset, detailId, onDetail, onOpenTool }: {
  turn: WorkTurn; drafts?: readonly MessageDraft[]; active: boolean; waiting: boolean; anchoredId?: string; clockOffset: number; detailId: string | null;
  onDetail: (id: string | null) => void; onOpenTool: OpenTool;
}) {
  const users = turn.messages.filter(message => message.kind === UnifiedMessageKind.USER);
  const results = turn.messages.filter(message => message.payload.case === "result");
  const lastResult = results.at(-1)?.payload;
  const result = lastResult?.case === "result" ? lastResult.value : undefined;
  const running = active && !result;
  // Each Steer, input sent while the Turn ran, starts a segment of the Turn.
  // A Turn a background task started has no user message before its work.
  const segments: { user?: UnifiedMessage; process: UnifiedMessage[] }[] = [{ process: [] }];
  for (const message of turn.messages) {
    if (message.payload.case === "result") continue;
    const current = segments.at(-1)!;
    if (message.kind !== UnifiedMessageKind.USER) current.process.push(message);
    else if (!current.user && !current.process.length) current.user = message;
    else segments.push({ user: message, process: [] });
  }
  // Errors without turn attribution stay visible without inventing a turn.
  if (!turn.turnId && !users.length) return <article className="wm-turn">{segments[0].process.map(message => <ProcessMessage key={message.id} message={message} detailId={detailId} onDetail={onDetail} />)}{results.map(message => <Result key={message.id} message={message} />)}</article>;
  const start = turn.messages[0]?.timestamp;
  const seconds = Math.max(0, Math.floor((result ? Number(result.durationMs) : 0) / 1000));
  const steps = countSteps(turn.messages);
  const worked = seconds ? `Worked for ${duration(seconds)}${steps ? ` · ${steps} ${steps === 1 ? "step" : "steps"}` : ""}` : "View work";
  const label: ReactNode = result ? result.status === ResultStatus.SUCCESS ? worked : result.status === ResultStatus.FAILED ? "Work failed" : result.status === ResultStatus.TIMED_OUT ? "Work timed out" : result.status === ResultStatus.REQUIRES_INPUT ? "Waiting for input" : `Stopped after ${duration(seconds)}`
    : running ? waiting ? "Waiting for your response" : <WorkingFor since={start ? timestampDate(start).getTime() + clockOffset : undefined} /> : "View work";
  // A new user message is placed a third down the view with room reserved
  // below it, through the end of its Turn, Result included. The echo of an
  // anchored local bubble takes that room over, so the view stays where it is.
  const anchored = (user?: UnifiedMessage) => Boolean(user && anchoredId && (user.id === anchoredId || `local-${echoedInputId(user)}` === anchoredId));
  const anchorIndex = segments.findIndex(segment => anchored(segment.user));
  const parts = segments.map((segment, index) => {
    const last = index === segments.length - 1;
    const before = secondsBetween(segment.user ?? segment.process[0], segments[index + 1]?.user) ?? 0;
    return <div className="wm-segment" key={segment.user?.id ?? "process"}>
      {segment.user && <UserMessage user={segment.user} />}
      <Segment messages={segment.process} drafts={last ? drafts : []} running={last && running} settled={!last || result?.status === ResultStatus.SUCCESS} shown={last ? Boolean(segment.process.length || drafts.length || running || result) : segment.process.length > 0}
        label={last ? label : `Worked for ${duration(before)} before your update`} detailId={detailId} onDetail={onDetail} onOpenTool={onOpenTool} />
    </div>;
  });
  const ending = results.map(message => <Result key={message.id} message={message} />);
  return <article className="wm-turn" data-turn-id={turn.turnId}>
    {anchorIndex < 0 ? <>{parts}{ending}</> : <>{parts.slice(0, anchorIndex)}<div className="wm-anchored">{parts.slice(anchorIndex)}{ending}</div></>}
  </article>;
});

// The running clock ticks alone, so a long Turn is not rendered every second.
function WorkingFor({ since }: { since?: number }) {
  const now = useNow(1000);
  return <span className="wm-thinking">{`Working for ${duration(Math.max(0, Math.floor((since === undefined ? 0 : now - since) / 1000)))}`}</span>;
}

// Input sent during a Turn shows at once, after everything shown; its dashed
// outline alone marks it as not yet read. Its echo replaces it where the
// conversation records it.
function LocalInputs({ inputs, anchoredId }: { inputs: LocalInput[]; anchoredId?: string }) {
  return <div className="wm-local-inputs" data-new-user-anchor={inputs.some(input => `local-${input.id}` === anchoredId) || undefined}>
    {inputs.map(input => <div key={input.id} className="wm-user wm-user-unread" id={`wm-user-local-${input.id}`}><p tabIndex={-1}>{input.text}<span className="sr-only"> (not read yet)</span></p></div>)}
  </div>;
}

function UserMessage({ user }: { user: UnifiedMessage }) {
  return <div className="wm-user" id={`wm-user-${user.id}`} data-message-id={user.id} data-input-id={echoedInputId(user) || undefined}><p tabIndex={-1}>{user.payload.case === "message" && user.payload.value.content.map((block, index) =>
    block.type === ContentBlockType.TEXT ? <Fragment key={index}>{index > 0 ? "\n\n" : ""}{block.text}</Fragment>
      : block.type === ContentBlockType.IMAGE ? /^(image\/(png|jpeg|gif|webp))$/.test(block.mimeType)
        ? <img key={index} src={`data:${block.mimeType};base64,${block.text}`} alt="Attached image" loading="lazy" decoding="async" />
        : <span key={index}>Image unavailable</span>
      : null,
  )}</p></div>;
}

// A segment's process is collapsed once settled: a successful Turn's last
// segment, or any segment a later Steer followed. Otherwise it stays open.
// The running segment's title sticks to the top of the reading area: it is the
// Turn's only live status.
function Segment({ messages, drafts, running, settled, shown, label, detailId, onDetail, onOpenTool }: {
  messages: UnifiedMessage[]; drafts: readonly MessageDraft[]; running: boolean; settled: boolean; shown: boolean; label: ReactNode;
  detailId: string | null; onDetail: (id: string | null) => void; onOpenTool: OpenTool;
}) {
  const processId = useId();
  const phase = settled ? "completed" : "process";
  const [expanded, setExpanded] = useState({ process: true, completed: false });
  const open = expanded[phase];
  if (!shown) return null;
  return <>
    <Button variant="ghost" className="wm-process-toggle" data-live={running || undefined} aria-expanded={open} aria-controls={processId} onPress={() => setExpanded(value => ({ ...value, [phase]: !open }))}><span>{label}</span><ChevronDown size={15} className={open ? "wm-chevron-open" : ""} aria-hidden="true" /></Button>
    <div className="wm-process" id={processId} hidden={!open}>{open && <Process messages={messages} drafts={drafts} running={running} detailId={detailId} onDetail={onDetail} onOpenTool={onOpenTool} />}</div>
  </>;
}

function Result({ message }: { message: UnifiedMessage }) {
  const [copied, setCopied] = useState(false);
  const [failed, setFailed] = useState(false);
  if (message.payload.case !== "result") return null;
  const text = message.payload.value.text;
  const time = message.timestamp ? timestampDate(message.timestamp) : undefined;
  return <div className="wm-result" id={`wm-message-${message.id}`} data-message-id={message.id}>
    <Markdown>{text}</Markdown>
    <div className="wm-result-actions"><Button size="sm" variant="ghost" isIconOnly aria-label={copied ? "Copied" : "Copy response"} onPress={async () => {
      try { await navigator.clipboard.writeText(text); setCopied(true); setFailed(false); } catch { setFailed(true); }
    }}>{copied ? <Check size={17} /> : <Copy size={17} />}</Button>{time && <time dateTime={time.toISOString()} title={`Received ${time.toLocaleString("en-US")}`}>{time.toLocaleString("en-US", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })}</time>}{failed && <span role="alert">Could not copy. Select the text to copy it.</span>}</div>
  </div>;
}
