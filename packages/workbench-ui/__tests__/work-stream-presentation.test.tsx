import { act, cleanup, render, renderHook, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useEffect } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { PendingInteractionSchema, ResultStatus, UnifiedMessageKind, UnifiedMessageSchema, type UnifiedMessage } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";
import { afterEach, expect, it, vi } from "vitest";
import { WorkMessageFlow } from "../components/work/work-message-flow";
import { WorkInteraction } from "../components/work/work-interaction";
import { useWorkConversation } from "../hooks/use-work-conversation";
import { useOwnerAnnouncements } from "../hooks/use-owner-announcements";
import { toolGroupSummary } from "../lib/work-tool-activity";
import { streamFeed, textMessage } from "./support/work-message-stream";

const api = vi.hoisted(() => ({ list: vi.fn(), watch: vi.fn(), respond: vi.fn() }));
vi.mock("../lib/client", () => ({ streamClient: { listMessagesBySession: api.list, watchStream: api.watch }, agentWorkClient: { respondToInteraction: api.respond } }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });

const base = 1700000000000;
const at = (seconds: number, value: UnifiedMessage) => create(UnifiedMessageSchema, { ...value, timestamp: timestampFromDate(new Date(base + seconds * 1000)) });
const action = (id: string, seconds: number, toolName: string, summary: string) => at(seconds, create(UnifiedMessageSchema, { id, turnId: "turn", agentWorkId: "work", agent: "", kind: UnifiedMessageKind.ACTION, payload: { case: "action", value: { toolCallId: `call-${id}`, toolName, summary } } }));
const observation = (id: string, seconds: number, isError = false) => at(seconds, create(UnifiedMessageSchema, { id: `${id}-out`, turnId: "turn", agentWorkId: "work", agent: "", kind: UnifiedMessageKind.OBSERVATION, payload: { case: "observation", value: { toolCallId: `call-${id}`, isError } } }));
const user = (id: string, seconds: number, text: string, inputId = "") => {
  const message = at(seconds, textMessage(id, "turn", UnifiedMessageKind.USER, text));
  if (message.payload.case === "message") message.payload.value.inputId = inputId;
  return message;
};
const result = (seconds: number, durationMs: bigint) => at(seconds, create(UnifiedMessageSchema, { id: "result", turnId: "turn", agentWorkId: "work", agent: "", kind: UnifiedMessageKind.RESULT, payload: { case: "result", value: { status: ResultStatus.SUCCESS, text: "All done", durationMs } } }));

function serve(messages: UnifiedMessage[]) {
  api.list.mockImplementation(({ kinds }) => Promise.resolve({ messages: kinds?.length ? messages.filter(message => kinds.includes(message.kind)) : messages, hasMore: false }));
  return streamFeed(api.watch);
}

let conversation: ReturnType<typeof useWorkConversation> | undefined;
const expose = (value: ReturnType<typeof useWorkConversation>) => { conversation = value; };
function Page({ currentTurnId = "turn" }: { currentTurnId?: string }) {
  const value = useWorkConversation("work");
  useEffect(() => expose(value));
  return <WorkMessageFlow conversation={value} currentTurnId={currentTurnId} waiting={false} onOpenTool={vi.fn()} />;
}
const show = (page = <Page />) => render(<QueryClientProvider client={new QueryClient()}>{page}</QueryClientProvider>);

it("counts each kind of call once a group is closed, failures included", () => {
  expect(toolGroupSummary([{ toolName: "Read", failed: false }, { toolName: "Grep", failed: false }, { toolName: "Read", failed: false }, { toolName: "Bash", failed: true }]))
    .toBe("Read 2 files, searched code, ran a command · 1 failed");
  expect(toolGroupSummary([{ toolName: "TodoWrite", failed: false }, { toolName: "TodoWrite", failed: false }])).toBe("Used TodoWrite 2 times");
});

// The running group reads "Using tools", animated as the live activity; its
// rows are fixed and only their state mark changes. No "Thinking…" line
// stands in for the live status.
it("keeps the running group's rows fixed while only their state marks change", async () => {
  const deliver = serve([user("u", 0, "Fix the build"), action("read", 1, "Read", "src/app.ts"), observation("read", 3), action("run", 4, "Bash", "pnpm test")]);
  show();
  const group = await screen.findByRole("button", { name: "Using tools" });
  expect(screen.queryByText("Thinking…")).not.toBeInTheDocument();
  expect(within(group).getByText("Using tools")).toHaveClass("wm-thinking");
  await userEvent.click(group);
  const rows = screen.getAllByRole("listitem");
  expect(rows.map(row => within(row).getByRole("button").textContent)).toEqual(["Read src/app.ts", "Run pnpm test"]);
  expect(rows[0]).toHaveTextContent("2s");
  expect(within(rows[1]).getByText("Running")).toBeInTheDocument();
  await act(async () => deliver(observation("run", 9, true)));
  expect(screen.getAllByRole("listitem")[1]).toHaveTextContent("Failed");
  expect(within(screen.getAllByRole("listitem")[1]).getByRole("button").textContent).toBe("Run pnpm test");
  // What follows closes the group; its title becomes the count, once.
  await act(async () => deliver(at(10, textMessage("note", "turn", UnifiedMessageKind.ASSISTANT, "The test fails on a fixture."))));
  const closed = await screen.findByRole("button", { name: "Read a file, ran a command · 1 failed" });
  expect(closed).toHaveAttribute("aria-expanded", "true");
  expect(within(closed).getByText("Read a file, ran a command · 1 failed")).not.toHaveClass("wm-thinking");
});

it("titles a finished Turn with its duration and steps", async () => {
  serve([user("u", 0, "Fix the build"), action("read", 1, "Read", "src/app.ts"), observation("read", 2), action("run", 3, "Bash", "pnpm test"), observation("run", 5), result(125, 125_000n)]);
  show(<Page currentTurnId="" />);
  expect(await screen.findByRole("button", { name: "Worked for 2m 5s · 2 steps" })).toHaveAttribute("aria-expanded", "false");
  expect(screen.getByText("All done")).toBeVisible();
});

// Input sent during a Turn shows at once as a dashed bubble; its echo, matched
// by input ID, replaces it where the conversation records it.
it("replaces the unread bubble with the echoed input it names", async () => {
  const deliver = serve([user("u", 0, "Fix the build"), action("run", 1, "Bash", "pnpm test")]);
  show();
  await screen.findByRole("button", { name: "Using tools" });
  act(() => conversation!.addLocalInput({ id: "input-1", text: "Also keep Retry visible" }));
  const bubble = screen.getByText("Also keep Retry visible").closest(".wm-user")!;
  expect(bubble).toHaveClass("wm-user-unread");
  expect(conversation!.newUserId).toBe("local-input-1");
  await act(async () => deliver(user("steer", 3, "Also keep Retry visible", "input-1")));
  const echoed = await screen.findByText("Also keep Retry visible");
  expect(echoed.closest(".wm-user")).not.toHaveClass("wm-user-unread");
  expect(screen.getAllByText("Also keep Retry visible")).toHaveLength(1);
  // The echo keeps the viewport where the bubble put it.
  expect(conversation!.newUserId).toBe("local-input-1");
  expect(screen.getByRole("button", { name: /before your update/ })).toBeInTheDocument();
});

it("keeps the bubble when another input's echo arrives, which is a new user message", async () => {
  const deliver = serve([user("u", 0, "Fix the build")]);
  show();
  await screen.findByText("Fix the build");
  act(() => conversation!.addLocalInput({ id: "input-1", text: "Mine" }));
  await act(async () => deliver(user("other", 2, "Sent elsewhere", "input-0")));
  expect(screen.getByText("Mine").closest(".wm-user")).toHaveClass("wm-user-unread");
  expect(conversation!.newUserId).toBe("other");
});

it("removes the bubble of input that was not accepted", async () => {
  serve([user("u", 0, "Fix the build")]);
  show();
  await screen.findByText("Fix the build");
  act(() => conversation!.addLocalInput({ id: "input-1", text: "Also this" }));
  expect(screen.getByText("Also this")).toBeInTheDocument();
  act(() => conversation!.dropLocalInput("input-1"));
  expect(screen.queryByText("Also this")).not.toBeInTheDocument();
});

it("names the rule Always allow remembers in this Work and how long the request waited", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    serve([]);
    const request = create(PendingInteractionSchema, { id: "permission", toolName: "Bash", toolCallId: "call", prompt: "Run pnpm test?", canAlwaysAllow: true, suggestedRules: [{ toolName: "Bash", ruleContent: "pnpm test:*" }] });
    api.respond.mockResolvedValue({});
    show(<WorkInteraction workId="work" request={request} onResponded={vi.fn()} />);
    const always = screen.getByRole("button", { name: /Always allow in this Work/ });
    expect(always).toHaveTextContent("Bash(pnpm test:*)");
    expect(screen.getByText("Waiting 0s")).toBeInTheDocument();
    await act(async () => { vi.advanceTimersByTime(3000); });
    expect(screen.getByText("Waiting 3s")).toBeInTheDocument();
    await userEvent.click(always);
    expect(api.respond).toHaveBeenCalledWith(expect.objectContaining({ interactionId: "permission", allow: true, alwaysAllow: true }));
  } finally { vi.useRealTimers(); }
});

it("announces each event once and marks the title only while the page is hidden", () => {
  const hidden = vi.spyOn(document, "hidden", "get");
  document.title = "Work";
  const { result: announcements } = renderHook(() => useOwnerAnnouncements());
  hidden.mockReturnValue(false);
  act(() => announcements.current.announce("The agent read your update"));
  expect(announcements.current.text.trim()).toBe("The agent read your update");
  expect(document.title).toBe("Work");
  hidden.mockReturnValue(true);
  act(() => announcements.current.announce("Turn finished", "Turn finished"));
  const first = announcements.current.text;
  act(() => announcements.current.announce("Turn finished", "Turn finished"));
  expect(announcements.current.text).not.toBe(first);
  expect(document.title).toBe("Turn finished · Work");
  hidden.mockReturnValue(false);
  act(() => { document.dispatchEvent(new Event("visibilitychange")); });
  expect(document.title).toBe("Work");
  hidden.mockRestore();
});

// Regression: the room reserved below a new user message ended above the
// Result, so a live Result arrived under a gap two thirds of the view tall.
it("reserves the new turn's room through its Result", async () => {
  const deliver = serve([]);
  show(<Page currentTurnId="" />);
  await act(async () => deliver(user("u", 0, "Fix the build")));
  await act(async () => deliver(result(5, 5_000n)));
  const reserved = (await screen.findByText("All done")).closest(".wm-anchored");
  expect(reserved).not.toBeNull();
  expect(reserved!.querySelector(".wm-user")).toHaveTextContent("Fix the build");
});

// Regression: message times come from the server's clock, so a server ahead
// of the browser held the running clock at 0s for a short Turn.
it("counts the running Turn on the browser's clock when the server's runs ahead", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    const deliver = serve([]);
    show();
    const ahead = create(UnifiedMessageSchema, { ...textMessage("u", "turn", UnifiedMessageKind.USER, "Fix the build"), timestamp: timestampFromDate(new Date(Date.now() + 30_000)) });
    await act(async () => deliver(ahead));
    await act(async () => { vi.advanceTimersByTime(4000); });
    expect(screen.getByRole("button", { name: /Working for [34]s/ })).toBeInTheDocument();
  } finally { vi.useRealTimers(); }
});
