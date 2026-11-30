import { act, cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { ResultStatus, UnifiedMessageKind, UnifiedMessageSchema, type UnifiedMessage } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";
import { afterEach, expect, it, vi } from "vitest";
import { WorkMessageFlow } from "../components/work/work-message-flow";
import { useWorkConversation } from "../hooks/use-work-conversation";
import { liveFeed, textMessage } from "./support/work-message-stream";

// The main Agent's text is told live as Message Drafts before the conversation
// records it. These tests drive a Work's stream frame by frame and read the
// conversation as the reader sees it.

const api = vi.hoisted(() => ({ list: vi.fn(), watch: vi.fn() }));
vi.mock("../lib/client", () => ({ streamClient: { listMessagesBySession: api.list, watchStream: api.watch }, agentWorkClient: {} }));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.restoreAllMocks(); });

const base = 1700000000000;
const at = (seconds: number, value: UnifiedMessage) => create(UnifiedMessageSchema, { ...value, timestamp: timestampFromDate(new Date(base + seconds * 1000)) });
const user = at(0, textMessage("u", "turn", UnifiedMessageKind.USER, "Explain the build"));
/** The recorded assistant text a Message Draft becomes. */
function recorded(id: string, seconds: number, text: string, draftKey: string, turnId = "turn") {
  const message = at(seconds, textMessage(id, turnId, UnifiedMessageKind.ASSISTANT, text));
  if (message.payload.case === "message") message.payload.value.draftKey = draftKey;
  return message;
}

const action = at(1, create(UnifiedMessageSchema, { id: "run", turnId: "turn", agentWorkId: "work", agent: "", kind: UnifiedMessageKind.ACTION, payload: { case: "action", value: { toolCallId: "call-run", toolName: "Bash", summary: "pnpm build" } } }));
const cancelled = (seconds: number) => at(seconds, create(UnifiedMessageSchema, { id: "result", turnId: "turn", agentWorkId: "work", agent: "", kind: UnifiedMessageKind.RESULT, payload: { case: "result", value: { status: ResultStatus.CANCELLED, durationMs: 4000n } } }));

function Page() {
  const conversation = useWorkConversation("work");
  return <WorkMessageFlow conversation={conversation} currentTurnId="turn" waiting={false} onOpenTool={vi.fn()} />;
}
async function open(history: UnifiedMessage[] = [user]) {
  api.list.mockImplementation(({ kinds }) => Promise.resolve({ messages: kinds?.length ? history.filter(message => kinds.includes(message.kind)) : history, hasMore: false }));
  const feed = liveFeed(api.watch);
  render(<QueryClientProvider client={new QueryClient()}><Page /></QueryClientProvider>);
  await screen.findByText("Explain the build");
  return feed;
}

it("shows a Message Draft growing as its increments arrive", async () => {
  const feed = await open();
  act(() => { feed.draft("m1:0", 0, "The build "); feed.draft("m1:0", 10, "uses Vite."); });
  expect(await screen.findByText("The build uses Vite.")).toBeVisible();
});

// A reader that missed an increment keeps what it has until the next frame at
// offset 0, which holds the whole text so far.
it("waits out a gap and catches up on the next whole-text frame", async () => {
  const feed = await open();
  act(() => { feed.draft("m1:0", 0, "The build "); feed.draft("m1:0", 15, "Vite."); });
  expect(await screen.findByText("The build")).toBeVisible();
  expect(screen.queryByText(/Vite/)).not.toBeInTheDocument();
  act(() => feed.draft("m1:0", 0, "The build uses Vite."));
  expect(await screen.findByText("The build uses Vite.")).toBeVisible();
  // Offsets count code points: an emoji is one.
  act(() => { feed.draft("m2:0", 0, "Done 🎉"); feed.draft("m2:0", 6, " now."); });
  expect(await screen.findByText("Done 🎉 now.")).toBeVisible();
});

// The recorded message takes the draft's place, and frames for it that arrive
// late, as frames on another subject may, change nothing.
it("replaces a Message Draft with its recorded message and drops its late frames", async () => {
  const feed = await open();
  act(() => feed.draft("m1:0", 0, "Checking the config"));
  await screen.findByText("Checking the config");
  act(() => feed.message(recorded("a1", 2, "Checking the config.", "m1:0")));
  expect(await screen.findByText("Checking the config.")).toBeVisible();
  expect(screen.queryByText("Checking the config")).not.toBeInTheDocument();
  act(() => { feed.draft("m1:0", 19, "."); feed.draft("m1:0", 0, "Checking the config."); feed.draft("m2:0", 0, "Next step"); });
  await screen.findByText("Next step");
  expect(screen.getAllByText("Checking the config.")).toHaveLength(1);
});

// A cancelled Turn that recorded none of the text shows none of it, and frames
// still in flight for the ended Turn bring nothing back.
it("drops the Turn's Message Drafts when its result arrives", async () => {
  const feed = await open();
  act(() => feed.draft("m1:0", 0, "Half a sentence"));
  await screen.findByText("Half a sentence");
  act(() => { feed.message(cancelled(4)); feed.draft("m1:0", 0, "Half a sentence more"); });
  await screen.findByRole("button", { name: /Stopped after/ });
  expect(screen.queryByText(/Half a sentence/)).not.toBeInTheDocument();
});

// After a reconnect, history holds what was recorded; a draft resumes only from
// its next whole-text frame, since the increments missed meanwhile are gone.
it("clears Message Drafts on reconnect and resumes from the next whole-text frame", async () => {
  vi.spyOn(Math, "random").mockReturnValue(0);
  const feed = await open();
  act(() => feed.draft("m1:0", 0, "Reading the logs"));
  await screen.findByText("Reading the logs");
  act(() => { feed.end(); feed.draft("m1:0", 30, " closely"); });
  await vi.waitFor(() => expect(api.watch).toHaveBeenCalledTimes(2));
  await vi.waitFor(() => expect(screen.queryByText(/Reading the logs/)).not.toBeInTheDocument());
  act(() => feed.draft("m1:0", 0, "Reading the logs, then the config"));
  expect(await screen.findByText("Reading the logs, then the config")).toBeVisible();
});

// A draft the Harness abandoned, as when it retried the model request, ends
// with an empty whole-text frame: it leaves nothing behind, not even a place
// that would close the running tool group.
it("removes a Message Draft that ends empty and keeps the running tool group open", async () => {
  const feed = await open([user, action]);
  act(() => feed.draft("m1:0", 0, "Let me try"));
  await screen.findByText("Let me try");
  act(() => feed.draft("m1:0", 0, ""));
  expect(await screen.findByRole("button", { name: "Using tools" })).toBeVisible();
  expect(screen.queryByText("Let me try")).not.toBeInTheDocument();
  act(() => feed.draft("m2:0", 0, "The retried reply"));
  expect(await screen.findByText("The retried reply")).toBeVisible();
  expect(screen.getAllByText(/reply|try/)).toHaveLength(1);
});

// A reader that joined mid-reply, or still holds an earlier Turn's drafts,
// may get a draft's recorded message before its late frames: they still bring
// nothing back.
it("drops late frames of a recorded draft whatever Turn the reader held", async () => {
  const feed = await open();
  act(() => feed.message(recorded("a1", 2, "Checking the config.", "m1:0")));
  await screen.findByText("Checking the config.");
  act(() => { feed.draft("m1:0", 0, "Checking the config"); feed.draft("m2:0", 0, "Next step"); });
  await screen.findByText("Next step");
  expect(screen.queryByText("Checking the config")).not.toBeInTheDocument();

  act(() => { feed.draft("o1:0", 0, "Earlier", "other-turn"); feed.message(recorded("a2", 3, "Reading the logs.", "m3:0")); });
  await screen.findByText("Reading the logs.");
  act(() => { feed.draft("m3:0", 0, "Reading the logs"); feed.draft("m4:0", 0, "Then the tests"); });
  await screen.findByText("Then the tests");
  expect(screen.queryByText("Reading the logs")).not.toBeInTheDocument();
});

// A process that ends mid-reply leaves no fragment: once the Work stops
// working, its drafts are gone even if no empty frame reached the reader.
it("drops Message Drafts once the Work stops working", async () => {
  const feed = await open();
  act(() => { feed.draft("m1:0", 0, "Half a sentence"); feed.state("working"); });
  await screen.findByText("Half a sentence");
  act(() => feed.state("stopped"));
  await vi.waitFor(() => expect(screen.queryByText("Half a sentence")).not.toBeInTheDocument());
});

// A Turn a background task started has no recorded message yet when its reply
// begins: its drafts still show, after everything recorded.
it("shows the Message Drafts of a Turn without recorded messages", async () => {
  const feed = await open();
  act(() => feed.draft("b1:0", 0, "The background build finished", "background-turn"));
  expect(await screen.findByText("The background build finished")).toBeVisible();
  act(() => feed.message(recorded("a1", 5, "The background build finished.", "b1:0", "background-turn")));
  expect(await screen.findByText("The background build finished.")).toBeVisible();
  expect(screen.queryByText("The background build finished")).not.toBeInTheDocument();
});
