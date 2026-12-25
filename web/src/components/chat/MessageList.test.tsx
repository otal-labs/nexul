import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { act } from "react";
import { MemoryRouter } from "react-router";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import type { Conversation } from "@nexul/client-core/chat";
import { unknownPerson } from "@nexul/client-core/person";

import { api } from "@/api/client";
import { MessageList } from "@/components/chat/MessageList";
import { getTrailsKey } from "@/hooks/TrailHooks";
import type { Message } from "@/models/Chat";
import type { Handoff } from "@/models/Handoff";
import type { ActivityEntry, Trail } from "@/models/Trail";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import { usePlayRunStore } from "@/stores/playRunStore";
import { loadRichtext } from "@/hooks/useRichtext";

// Every message and the stream bubble sit in a scroller item, so counting item renders counts what one update repaints.
const items = vi.hoisted(() => ({ renders: 0 }));
vi.mock("@/components/ui/message-scroller", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/components/ui/message-scroller")>();
  return {
    ...actual,
    MessageScrollerItem: (props: Parameters<typeof actual.MessageScrollerItem>[0]) => {
      items.renders += 1;
      return actual.MessageScrollerItem(props);
    },
  };
});

const conversation: Conversation = {
  id: "c1",
  workspace_id: "ws-1",
  kind: "channel",
  name: "general",
  created_by: "u1",
  created_at: "2026-08-26T00:00:00Z",
  updated_at: "2026-08-26T00:00:00Z",
};

const message = (overrides: Partial<Message>): Message => ({
  id: "m1",
  conversation_id: "c1",
  author_id: "u1",
  author_kind: "user",
  body: "hello",
  mentions: null,
  created_at: "2026-08-26T00:00:00Z",
  updated_at: "2026-08-26T00:00:00Z",
  ...overrides,
});

const noopAsync = async () => {};

const renderList = (messages: Message[], onInterruptAgent = vi.fn()) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MessageList
        conversation={conversation}
        messages={messages}
        currentUserId="u1"
        resolveAuthor={unknownPerson}
        onEdit={noopAsync}
        onDelete={noopAsync}
        onInterruptAgent={onInterruptAgent}
      />
    </QueryClientProvider>,
  );

beforeEach(() => {
  useAgentStreamStore.setState({ streams: {} });
  usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
});

// The Agent's prose renders through the docs' pipeline, loaded on first use; here it is in before the first render.
beforeAll(() => loadRichtext());

describe("MessageList agent stream bubble lifecycle", () => {
  it("renders the in-progress bubble once a frame lands in the store, with a stop button while streaming, and replaces its text as later frames arrive", () => {
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "stream-1", text: "Looking", streaming: true }));
    renderList([message({})]);

    expect(screen.getByText("Agent")).toBeInTheDocument();
    expect(screen.getByText("Looking")).toBeInTheDocument();
    expect(screen.getByLabelText("Stop agent")).toBeInTheDocument();

    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "stream-1", text: "Looking into it now", streaming: true }));
    expect(screen.queryByText("Looking")).not.toBeInTheDocument();
    expect(screen.getByText("Looking into it now")).toBeInTheDocument();
  });

  it("renders only the stream bubble for each streamed token, never the messages above it", () => {
    const history = Array.from({ length: 5 }, (_, i) =>
      message({ id: `m${i}`, author_id: i % 2 === 0 ? "u1" : "u2", body: `Message ${i}`, created_at: `2026-08-26T00:0${i}:00Z` }),
    );
    renderList(history);
    items.renders = 0;

    for (const text of ["Looking", "Looking into", "Looking into it"]) {
      act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "stream-1", text, streaming: true }));
    }

    expect(screen.getByText("Looking into it")).toBeInTheDocument();
    expect(items.renders).toBe(3);
  });

  it("calls onInterruptAgent when the stop button is clicked", async () => {
    const onInterruptAgent = vi.fn();
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "stream-1", text: "hi", streaming: true }));
    renderList([message({})], onInterruptAgent);

    await userEvent.click(screen.getByLabelText("Stop agent"));
    expect(onInterruptAgent).toHaveBeenCalledOnce();
  });

  it("shows the latest tool step as a transcript row while no text has arrived", () => {
    act(() =>
      useAgentStreamStore.getState().setStream("c1", {
        messageId: "",
        text: "",
        streaming: true,
        activity: '{"file_path":"main.go"}',
        activityKind: "tool_call",
        activityTool: "Read",
      }),
    );
    renderList([message({})]);
    expect(screen.getByText("Reading main.go")).toBeInTheDocument();
  });

  it("shows a tool step that follows the Agent's text, still working with a stop button", () => {
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "m-1", text: "Reading the handler.", streaming: true }));
    act(() =>
      useAgentStreamStore.getState().setStream("c1", {
        messageId: "m-1",
        text: "Reading the handler.",
        streaming: true,
        activity: '{"file_path":"main.go"}',
        activityKind: "tool_call",
        activityTool: "Read",
      }),
    );
    renderList([message({})]);
    expect(screen.getByText("Reading the handler.")).toBeInTheDocument();
    expect(screen.getByText("Reading main.go")).toBeInTheDocument();
    expect(screen.getByLabelText("Stop agent")).toBeInTheDocument();
  });

  it("hides the stop button once the frame stops streaming", () => {
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "stream-1", text: "done", streaming: false }));
    renderList([message({})]);
    expect(screen.getByText(/^Worked for/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Stop agent")).not.toBeInTheDocument();
  });

  it("the ephemeral bubble yields to the persisted message once the store is cleared (final chat.message.created)", () => {
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "stream-1", text: "Working on it", streaming: true }));
    const { rerender } = renderList([message({})]);
    expect(screen.getByText("Working on it")).toBeInTheDocument();

    // The pipeline's persisted reply lands as a normal message, and useLiveEvents clears the store.
    act(() => useAgentStreamStore.getState().clearStream("c1"));
    const finalMessages = [message({}), message({ id: "m2", author_kind: "agent", body: "Here's the final answer." })];
    rerender(
      <QueryClientProvider client={new QueryClient()}>
        <MessageList
          conversation={conversation}
          messages={finalMessages}
          currentUserId="u1"
          resolveAuthor={unknownPerson}
          onEdit={noopAsync}
          onDelete={noopAsync}
          onInterruptAgent={vi.fn()}
        />
      </QueryClientProvider>,
    );

    expect(screen.queryByText("Working on it")).not.toBeInTheDocument();
    expect(screen.getByText("Here's the final answer.")).toBeInTheDocument();
  });

  it("ignores another conversation's stream frame", () => {
    act(() => useAgentStreamStore.getState().setStream("other-conversation", { messageId: "stream-1", text: "not mine", streaming: true }));
    renderList([message({})]);
    expect(screen.queryByText("not mine")).not.toBeInTheDocument();
  });

  it("a live hand-off frame updates the hand-off's open conversation in place", async () => {
    const user = userEvent.setup();
    const test = { kind: "tool_call" as const, call_id: "c-1", tool: "Shell", summary: "go test -race ./internal/auth/...", at: "2026-10-04T10:00:00Z" };
    const diff = { kind: "tool_call" as const, call_id: "c-2", tool: "Shell", summary: "git diff internal/auth", at: "2026-10-04T10:00:05Z" };
    const helper = (overrides: Partial<Handoff>): Handoff => ({
      id: "sa-1",
      driver: "codex",
      model: "gpt-5-codex",
      title: "Review the auth module",
      prompt: "Check the token refresh for races",
      state: "running",
      reply: "",
      steps: [test],
      ...overrides,
    });
    const frame = (handoff: Handoff) => act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "", text: "", streaming: true, handoff }));

    frame(helper({}));
    renderList([message({})]);
    await user.click(screen.getByRole("button", { name: /^1 sub-agent, 1 working/ }));
    await user.click(screen.getByRole("button", { name: /Review the auth module/ }));
    const dialog = await screen.findByRole("dialog", { name: "Review the auth module" });
    expect(within(dialog).getByRole("button", { name: /^Running go test -race \.\/internal\/auth\/\.\.\./ })).toBeInTheDocument();

    frame(helper({ steps: [test, diff] }));
    expect(within(dialog).getByRole("button", { name: /^Running git diff internal\/auth/ })).toBeInTheDocument();

    frame(helper({ state: "done", steps: [test, diff], reply: "The refresh holds the lock throughout." }));
    expect(within(dialog).getByText("Done")).toBeInTheDocument();
    expect(within(dialog).getByText("The refresh holds the lock throughout.")).toBeInTheDocument();
  });

  it("a live frame with only hand-offs shows their sub-agents row without the thinking line", () => {
    const helper: Handoff = { id: "sa-1", driver: "codex", model: "", title: "Review the auth module", prompt: "Review it", state: "running", reply: "", steps: [] };
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "", text: "", streaming: true, handoff: helper }));
    renderList([message({})]);

    expect(screen.getByRole("button", { name: "1 sub-agent, 1 working" })).toBeInTheDocument();
    expect(screen.queryByText("Thinking")).not.toBeInTheDocument();
  });
});

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));
vi.mock("@/hooks/useCanActOnTrail", () => ({ useCanActOnTrail: () => true }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const questionBody = "```nexul-question\n" + JSON.stringify({ request_id: "req-1", questions: [{ id: "q1", text: "Proceed?", options: [{ label: "Yes" }, { label: "No" }] }] }) + "\n```";

const renderWithClient = (messages: Message[]) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MessageList
        conversation={conversation}
        messages={messages}
        currentUserId="u1"
        resolveAuthor={unknownPerson}
        onEdit={noopAsync}
        onDelete={noopAsync}
        onInterruptAgent={vi.fn()}
      />
    </QueryClientProvider>,
  );

describe("MessageList agent question", () => {
  it("renders the Agent's question message as the card", () => {
    renderWithClient([message({ id: "q", author_kind: "agent", body: questionBody })]);
    expect(screen.getByRole("heading", { name: "Proceed?" })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Yes" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send answer" })).toBeInTheDocument();
    expect(screen.queryByText(/nexul-question/)).not.toBeInTheDocument();
  });

  it("a note shows its file under its one-liner and leaves the question before it open", async () => {
    const file = { id: "f1", conversation_id: "c1", name: "handoff.md", content_type: "text/markdown; charset=utf-8", size: 12, uploaded_by: "u1", created_at: "2026-08-26T00:00:00Z" };
    vi.mocked(api.get).mockResolvedValueOnce({ data: [file] });
    renderWithClient([
      message({ id: "q", author_kind: "agent", body: questionBody }),
      message({ id: "n", author_kind: "agent", body: "Left a handoff", attachment_id: "f1" }),
    ]);
    expect(await screen.findByText("handoff.md")).toBeInTheDocument();
    expect(screen.getByText("Left a handoff")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send answer" })).toBeInTheDocument();
  });

  it("a question the thread already answered is read-only", () => {
    renderWithClient([
      message({ id: "q", author_kind: "agent", body: questionBody }),
      message({ id: "a", body: "Answered: Yes" }),
    ]);
    expect(screen.queryByRole("button", { name: "Send answer" })).not.toBeInTheDocument();
    expect(screen.getByText("Proceed?")).toBeInTheDocument();
  });
});

const secretBody = "```nexul-secret\n" + JSON.stringify({ id: "ti-1", label: "Acme API key", reason: "The check calls Acme's sandbox.", placeholder: "acme_test_..." }) + "\n```";

describe("MessageList agent secret request", () => {
  beforeEach(() => {
    vi.mocked(api.post).mockReset();
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
  });

  it("saving hands the value to the secret route and closes the card", async () => {
    const user = userEvent.setup();
    renderWithClient([message({ id: "s", author_kind: "agent", body: secretBody })]);
    expect(screen.getByRole("heading", { name: "Acme API key" })).toBeInTheDocument();
    expect(screen.queryByText(/nexul-secret/)).not.toBeInTheDocument();

    const field = screen.getByLabelText("Acme API key");
    expect(field).toHaveAttribute("type", "password");
    await user.type(field, "acme_test_1");
    await user.click(screen.getByRole("button", { name: "Save securely" }));

    expect(api.post).toHaveBeenCalledWith("/api/agent/conversations/c1/secret", { request_id: "ti-1", secret: "acme_test_1" });
    expect(await screen.findByText("Answered")).toBeInTheDocument();
    expect(screen.queryByLabelText("Acme API key")).not.toBeInTheDocument();
  });

  it("declining sends no value", async () => {
    const user = userEvent.setup();
    renderWithClient([message({ id: "s", author_kind: "agent", body: secretBody })]);
    await user.click(screen.getByRole("button", { name: "Decline" }));
    expect(api.post).toHaveBeenCalledWith("/api/agent/conversations/c1/secret", { request_id: "ti-1", secret: "" });
  });

  it("a request the thread already answered asks for nothing", () => {
    renderWithClient([
      message({ id: "s", author_kind: "agent", body: secretBody }),
      message({ id: "a", body: "Answered: saved the secret" }),
    ]);
    expect(screen.queryByRole("button", { name: "Save securely" })).not.toBeInTheDocument();
    expect(screen.getByText("Acme API key")).toBeInTheDocument();
  });
});

const ticketThread: Conversation = { ...conversation, kind: "ticket_thread", ticket_id: "t-1" };

const at = (sec: number) => `2026-09-18T10:00:${String(sec).padStart(2, "0")}Z`;
const read: ActivityEntry = { kind: "tool_result", call_id: "c-1", tool: "Read", summary: '{"file_path":"handler.go"}', at: at(2) };
const edit: ActivityEntry = { kind: "tool_result", call_id: "c-2", tool: "Edit", summary: "/src/handler.go", at: at(7) };
const reply: ActivityEntry = { kind: "text", summary: "Opened the PR.", detail: "Opened the PR: https://github.com/otal-labs/nexul/pull/51", at: at(30) };

const trail = (overrides: Partial<Trail>): Trail => ({
  id: "tr-1",
  workspace_id: "ws-1",
  play_id: "play-1",
  play_label: "Fix with AI",
  target_type: "ticket",
  target_id: "t-1",
  project_id: "p-1",
  conversation_id: "c1",
  starter_id: "u1",
  via: "web",
  selected_memory_ids: [],
  custom_instructions: "",
  computer_id: "",
  provider: "",
  model: "",
  harness_session_id: "sess-1",
  state: "done",
  started_at: at(0),
  ended_at: at(30),
  last_error: "",
  failure_reason: "",
  reply_message_id: "reply-1",
  activity: [read, edit, reply],
  ...overrides,
});

const renderThread = (messages: Message[], trails: Trail[]) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData([getTrailsKey, "ticket", "t-1", "steps"], trails);
  return render(
    <QueryClientProvider client={client}>
      <MessageList
        conversation={ticketThread}
        messages={messages}
        currentUserId="u1"
        resolveAuthor={unknownPerson}
        onEdit={noopAsync}
        onDelete={noopAsync}
        onInterruptAgent={vi.fn()}
      />
    </QueryClientProvider>,
  );
};

describe("MessageList play runs in a ticket thread", () => {
  it("the run's turn group sits above the reply it ended on, and the reply reads as prose with its PR chip", async () => {
    renderThread(
      [message({ body: "Started Fix with AI" }), message({ id: "reply-1", author_kind: "agent", body: "Opened the PR: https://github.com/otal-labs/nexul/pull/51" })],
      [trail({})],
    );
    expect(screen.getByText("Started Fix with AI")).toBeInTheDocument();
    const group = screen.getByRole("button", { name: /^Worked for 30s · explored 1 file, edited 1 file/ });
    expect(screen.getByRole("link", { name: /otal-labs\/nexul#51/ })).toHaveAttribute("href", "https://github.com/otal-labs/nexul/pull/51");
    expect(document.querySelector('[data-slot="bubble"]')).toHaveTextContent("Started Fix with AI");

    await userEvent.click(group);
    expect(screen.getByText("Explored 1 file")).toBeInTheDocument();
    expect(screen.getByText("Edited 1 file")).toBeInTheDocument();
    expect(screen.getAllByText("handler.go")).toHaveLength(2);
  });

  it("a running run's stream bubble shows the open turn group, one clock, and every step the frames carried under the step in flight", async () => {
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "", text: "", streaming: true, activity: "/src/handler.go", activityKind: "tool_call", activityTool: "Edit" }));
    act(() =>
      usePlayRunStore.getState().applyFrame({
        trail_id: "tr-1", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "running",
        activity: { ...edit, kind: "tool_call" }, ended_at: null, last_error: "",
      }),
    );
    renderThread([message({ body: "Started Fix with AI" })], [trail({ state: "running", ended_at: null, reply_message_id: "", activity: [read] })]);
    expect(screen.getAllByText(/^Working for \d+/)).toHaveLength(1);
    await userEvent.click(screen.getByRole("button", { name: /^Editing handler\.go/ }));
    expect(screen.getByText("Explored 1 file")).toBeInTheDocument();
    expect(screen.getByText("Editing 1 file")).toBeInTheDocument();
    expect(screen.getByLabelText("Stop agent")).toBeInTheDocument();
  });

  it("a play's question is answered on its trail, so the card stays open until the trail says otherwise", () => {
    const asked = { request_id: "req-1", questions: [{ id: "q1", text: "Proceed?", options: [{ label: "Yes" }, { label: "No" }] }], asked_at: at(5) };
    renderThread(
      [message({ body: "Started Fix with AI" }), message({ id: "q", author_kind: "agent", body: questionBody })],
      [trail({ state: "waiting", ended_at: null, reply_message_id: "", activity: [read, { kind: "question", call_id: "c-3", tool: "AskUserQuestion", summary: "Proceed?", at: at(5) }], question: asked })],
    );
    expect(screen.getByRole("button", { name: /Worked for 2s/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send answer" })).toBeInTheDocument();
  });

  it("a run that failed before replying leaves its turns above the runner's note", () => {
    renderThread(
      [message({ body: "Started Fix with AI" }), message({ id: "n", author_kind: "system", body: "Run failed: no harness update for 15m" })],
      [trail({ state: "failed", reply_message_id: "", last_error: "no harness update for 15m", activity: [read, { kind: "note", summary: "Run failed: no harness update for 15m", at: at(30) }] })],
    );
    expect(screen.getByRole("button", { name: /Worked for/ })).toBeInTheDocument();
    expect(screen.getByText("Run failed: no harness update for 15m").closest(".italic")).toBeInTheDocument();
  });
});

describe("MessageList grouping", () => {
  const from = (id: string, author: string, time: string) => message({ id, author_id: author, created_at: `2026-08-26T${time}Z`, updated_at: `2026-08-26T${time}Z` });

  it("shows one avatar, name and time gutter per run and a bubble per message, starting a new run after a long pause", () => {
    renderList([
      from("m1", "u2", "10:00:00"),
      from("m2", "u2", "10:00:20"),
      from("m3", "u2", "10:00:50"),
      from("m4", "u2", "10:10:50"),
    ]);
    expect(screen.getAllByText("u2")).toHaveLength(2);
    expect(document.querySelectorAll('[data-slot="bubble"]')).toHaveLength(4);
    expect(document.querySelectorAll("time")).toHaveLength(2);
  });

  it("opens each day with a divider naming it, and none between messages of the same day", () => {
    vi.useFakeTimers({ now: new Date(2026, 7, 27, 9, 0), toFake: ["Date"] });
    renderList([
      message({ id: "m1", author_id: "u2", created_at: new Date(2026, 7, 26, 10, 0).toISOString() }),
      message({ id: "m2", author_id: "u3", created_at: new Date(2026, 7, 26, 18, 0).toISOString() }),
      message({ id: "m3", author_id: "u2", created_at: new Date(2026, 7, 27, 8, 30).toISOString() }),
    ]);
    expect(screen.getAllByRole("separator").map((el) => el.textContent)).toEqual(["Yesterday", "Today"]);
    vi.useRealTimers();
  });

  it("keeps edit and delete on every message of your own run", () => {
    renderList([from("m1", "u1", "10:00:00"), from("m2", "u1", "10:00:20"), from("m3", "u1", "10:00:50")]);
    expect(screen.getAllByLabelText("Edit message")).toHaveLength(3);
    expect(screen.getAllByLabelText("Delete message")).toHaveLength(3);
  });
});

// The thread's list names each message's ticket, so a thread filed message by message reads none of the tickets.
describe("MessageList filed messages", () => {
  it("links each readable ticket by key and title without reading it, and shows nothing for one the viewer can't read", () => {
    const get = vi.mocked(api.get);
    get.mockClear();
    render(
      <MemoryRouter>
        <QueryClientProvider client={new QueryClient()}>
          <MessageList
            conversation={conversation}
            messages={[
              message({ id: "m1", ticket_id: "t-1", ticket_key: "ACME-7", ticket_title: "Login loops" }),
              message({ id: "m2", body: "no key", ticket_id: "t-2", ticket_title: "Disk full" }),
              message({ id: "m3", body: "not readable", ticket_id: "t-3" }),
            ]}
            currentUserId="u2"
            resolveAuthor={unknownPerson}
            onEdit={noopAsync}
            onDelete={noopAsync}
            onInterruptAgent={vi.fn()}
          />
        </QueryClientProvider>
      </MemoryRouter>,
    );

    expect(screen.getByRole("link", { name: "ACME-7 Login loops" })).toHaveAttribute("href", expect.stringMatching(/\/tickets\/ACME-7$/));
    expect(screen.getByRole("link", { name: "Disk full" })).toHaveAttribute("href", expect.stringMatching(/\/tickets\/t-2$/));
    expect(screen.getAllByRole("link").filter((link) => link.dataset.slot === "message-ticket")).toHaveLength(2);
    expect(screen.getAllByRole("link", { name: "Open ticket" }).map((link) => link.getAttribute("href"))).toEqual([
      expect.stringMatching(/\/tickets\/t-1$/), expect.stringMatching(/\/tickets\/t-2$/),
    ]);
    expect(get.mock.calls.filter(([path]) => String(path).startsWith("/api/tickets"))).toEqual([]);
  });
});

describe("MessageList scroll anchors", () => {
  const anchors = () => [...document.querySelectorAll('[data-scroll-anchor="true"]')].map((el) => el.getAttribute("data-message-id"));
  const askAgent = (id: string) => message({ id, body: "@Agent look", mentions: [{ kind: "agent", handle: "Agent" }] });

  it("anchors only the newest @Agent turn, so confirming a later message cannot jump back to an old one", () => {
    const { unmount } = renderList([askAgent("old"), message({ id: "reply", author_kind: "agent" }), askAgent("new")]);
    expect(anchors()).toEqual(["new"]);
    unmount();

    renderList([askAgent("old"), message({ id: "chatter" })]);
    expect(anchors()).toEqual([]);
  });
});

describe("MessageList play frames", () => {
  it("a frame for the running run repaints only its stream bubble, never the replies earlier runs ended on", () => {
    const done = [0, 1, 2].map((k) => trail({ id: `tr-${k}`, reply_message_id: `reply-${k}`, activity: [{ ...read, call_id: `c-${k}` }, reply] }));
    const running = trail({ id: "tr-live", state: "running", ended_at: null, reply_message_id: "", activity: [read] });
    const messages = done.flatMap((t) => [message({ id: `ask-${t.id}`, body: "Started Fix with AI" }), message({ id: t.reply_message_id, author_kind: "agent", body: "Opened the PR." })]);
    act(() => useAgentStreamStore.getState().setStream("c1", { messageId: "", text: "", streaming: true, activity: "/src/x.go", activityKind: "tool_call", activityTool: "Edit" }));
    renderThread(messages, [...done, running]);
    items.renders = 0;
    act(() =>
      usePlayRunStore.getState().applyFrame({
        trail_id: "tr-live", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "running",
        activity: { ...edit, kind: "tool_call" }, ended_at: null, last_error: "",
      }),
    );
    expect(items.renders).toBe(1);
  });
});
