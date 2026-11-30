import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AuthorKind } from "@nexul/client-core/chat";
import { unknownPerson } from "@nexul/client-core/person";

import { api } from "@/api/client";
import { MessageRow } from "@/components/chat/MessageRow";
import { useAgentStreamStore } from "@/stores/agentStreamStore";
import type { Message } from "@/models/Chat";
import type { HandoffState } from "@nexul/client-core/handoffs";

import type { Handoff } from "@/models/Handoff";
import type { Trail } from "@/models/Trail";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn(() => "the turn already started"),
}));
vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

const message = (overrides: Partial<Message>): Message => ({
  id: "m1",
  conversation_id: "c1",
  author_id: "u1",
  author_kind: "user" as AuthorKind,
  body: "hello",
  mentions: null,
  created_at: "2026-08-26T00:00:00Z",
  updated_at: "2026-08-26T00:00:00Z",
  ...overrides,
});

const noop = async () => {};

const renderRow = (ui: ReactNode) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  useAgentStreamStore.setState({ queued: {} });
});

describe("a message whose Agent turn waits in the queue", () => {
  it("says so, and Steer hands it to the turn under way", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: null });
    useAgentStreamStore.getState().setQueued("m1", true);
    renderRow(<MessageRow message={message({ body: "@Agent also this" })} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />);
    expect(screen.getByText("Queued, the Agent is busy")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "Steer" }));

    expect(api.post).toHaveBeenCalledWith("/api/agent/conversations/c1/steer", { message_id: "m1" });
    expect(screen.queryByText("Queued, the Agent is busy")).not.toBeInTheDocument();
  });

  it("keeps the line and shows why when the steer is refused", async () => {
    vi.mocked(api.post).mockRejectedValue(new Error("409"));
    useAgentStreamStore.getState().setQueued("m1", true);
    renderRow(<MessageRow message={message({})} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />);

    await userEvent.click(screen.getByRole("button", { name: "Steer" }));

    expect(toast.error).toHaveBeenCalledWith("the turn already started");
    expect(screen.getByText("Queued, the Agent is busy")).toBeInTheDocument();
  });
});

describe("MessageRow author_kind rendering", () => {
  it("renders your own message as a right-aligned bubble, no name header, with edit/delete controls", () => {
    renderRow(<MessageRow message={message({})} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />);
    expect(screen.queryByText("onik97")).not.toBeInTheDocument();
    expect(document.querySelector('[data-slot="message"]')?.getAttribute("data-align")).toBe("end");
    expect(screen.getByLabelText("Edit message")).toBeInTheDocument();
    expect(screen.getByLabelText("Delete message")).toBeInTheDocument();
  });

  it("marks a message written in T3 as such, on your side and on a teammate's", () => {
    renderRow(<MessageRow message={message({ via: "T3" })} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />);
    expect(screen.getByText("via T3")).toBeInTheDocument();
    renderRow(<MessageRow message={message({ id: "m2", author_id: "u2", via: "T3" })} author={unknownPerson("lena")} isOwn={false} onEdit={noop} onDelete={noop} />);
    expect(screen.getAllByText("via T3")).toHaveLength(2);
  });

  it("renders a teammate's message left-aligned with their login header", () => {
    renderRow(<MessageRow message={message({ author_id: "u2" })} author={unknownPerson("lena")} isOwn={false} onEdit={noop} onDelete={noop} />);
    expect(screen.getByText("lena")).toBeInTheDocument();
    expect(document.querySelector('[data-slot="message"]')?.getAttribute("data-align")).toBe("start");
    expect(screen.queryByLabelText("Edit message")).not.toBeInTheDocument();
  });

  it("renders an agent message as 'Agent' with an App badge and 'via <login>' attribution", () => {
    renderRow(
      <MessageRow
        message={message({ author_kind: "agent", author_id: "u1", body: "Here's the deploy status." })}
        author={unknownPerson("onik97")}
        isOwn
        onEdit={noop}
        onDelete={noop}
      />,
    );
    expect(screen.getByText("Agent")).toBeInTheDocument();
    expect(screen.getByText("App")).toBeInTheDocument();
    expect(screen.getByText("via onik97")).toBeInTheDocument();
    expect(screen.getByText("Here's the deploy status.")).toBeInTheDocument();
  });

  it("never shows edit/delete on an agent message, even when author_id matches the viewer", () => {
    renderRow(
      <MessageRow message={message({ author_kind: "agent", author_id: "u1" })} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />,
    );
    expect(screen.queryByLabelText("Edit message")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Delete message")).not.toBeInTheDocument();
  });

  it("renders a system message as a muted line with no avatar and no author header", () => {
    const onEdit = vi.fn();
    renderRow(
      <MessageRow
        message={message({ author_kind: "system", body: "@Agent needs a paired T3 Code computer." })}
        author={unknownPerson("onik97")}
        isOwn={false}
        onEdit={onEdit}
        onDelete={noop}
      />,
    );
    expect(screen.getByText("@Agent needs a paired T3 Code computer.")).toBeInTheDocument();
    expect(screen.queryByText("onik97")).not.toBeInTheDocument();
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Edit message")).not.toBeInTheDocument();
  });

  it("links the URL a system message carries, as a crash notice carries its ticket's", () => {
    renderRow(
      <MessageRow
        message={message({ author_kind: "system", body: "`web` crashed on `api`: exit 1. https://status.example.com/incidents/1" })}
        author={unknownPerson("onik97")}
        isOwn={false}
        onEdit={noop}
        onDelete={noop}
      />,
    );
    expect(screen.getByRole("link", { name: "https://status.example.com/incidents/1" })).toHaveAttribute("href", "https://status.example.com/incidents/1");
  });
});

describe("MessageRow attachment image rendering", () => {
  it("renders an attachment image line as an <img> with the alt text and no raw markdown text", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: new Blob(["png"]) });
    globalThis.URL.createObjectURL = vi.fn(() => "blob:shot");
    renderRow(
      <MessageRow
        message={message({ body: "look at this\n![shot.png](/api/attachments/a-9)" })}
        author={unknownPerson("onik97")}
        isOwn={false}
        onEdit={noop}
        onDelete={noop}
      />,
    );
    const img = await screen.findByAltText("shot.png");
    expect(img).toHaveAttribute("src", "blob:shot");
    expect(screen.getByText("look at this")).toBeInTheDocument();
    expect(screen.queryByText(/!\[shot\.png\]/)).not.toBeInTheDocument();
  });
});

describe("MessageRow as the Agent's turn", () => {
  it("renders an agent reply as markdown prose, no bubble", () => {
    renderRow(
      <MessageRow message={message({ author_kind: "agent", body: "Ran `go test`, all green." })} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />,
    );
    expect(screen.getByText("go test", { selector: "code" })).toBeInTheDocument();
    expect(document.querySelector('[data-slot="bubble"]')).toBeNull();
  });

  it("renders the run's turns above the reply when a trail led to it", async () => {
    const trail = { id: "tr-1", state: "done", activity: [] } as unknown as Trail;
    const entries = [{ kind: "tool_result" as const, call_id: "c-1", tool: "Bash", summary: "go test ./...", at: "2026-09-18T10:00:05Z" }];
    renderRow(
      <MessageRow
        message={message({ author_kind: "agent", body: "All green." })}
        author={unknownPerson("onik97")}
        isOwn
        trailBlock={{ trail, turns: [{ kind: "turn", entries, running: false, from: "2026-09-18T10:00:00Z", until: "2026-09-18T10:00:05Z" }] }}
        onEdit={noop}
        onDelete={noop}
      />,
    );
    await userEvent.click(screen.getByRole("button", { name: /Worked for 5s/ }));
    expect(screen.getByText("go test ./...")).toBeInTheDocument();
    expect(screen.getByText("All green.")).toBeInTheDocument();
  });
});

const handoff = (overrides: Partial<Handoff>): Handoff => ({
  id: "sa-1",
  driver: "claudeAgent",
  model: "claude-sonnet-4-5",
  title: "Review the auth module",
  prompt: "Check the token refresh for races",
  state: "done",
  reply: "",
  steps: [],
  ...overrides,
});

const openSubAgents = (user: ReturnType<typeof userEvent.setup>) => user.click(screen.getByRole("button", { name: /^\d+ sub-agents?,/ }));

describe("MessageRow hand-offs", () => {
  it("folds every hand-off into one row counting them by state, which opens to a row per agent naming its state", async () => {
    const user = userEvent.setup();
    const states: [HandoffState, string][] = [
      ["running", "Running"],
      ["done", "Done"],
      ["failed", "Failed"],
      ["interrupted", "Interrupted"],
      ["left_running", "Left running"],
    ];
    const handoffs = states.map(([state], i) => handoff({ id: `sa-${i}`, title: `Helper ${i}`, state }));
    renderRow(
      <MessageRow message={message({ author_kind: "agent", body: "Every helper reported back.", handoffs })} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />,
    );

    expect(screen.getByRole("button", { name: "5 sub-agents, 1 working, 1 failed, 1 left running, 1 interrupted, 1 done" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Helper/ })).not.toBeInTheDocument();
    await openSubAgents(user);
    expect(screen.getAllByRole("button", { name: /^Helper/ })).toHaveLength(5);
    states.forEach(([, label], i) => expect(screen.getByRole("button", { name: `Helper ${i} claude-sonnet-4-5, ${label}` })).toBeInTheDocument());
  });

  it("names a row without a model by its title and state alone", async () => {
    const user = userEvent.setup();
    renderRow(
      <MessageRow
        message={message({ author_kind: "agent", body: "Done.", handoffs: [handoff({ model: "" })] })}
        author={unknownPerson("onik97")}
        isOwn
        onEdit={noop}
        onDelete={noop}
      />,
    );

    await openSubAgents(user);
    expect(screen.getByRole("button", { name: "Review the auth module, Done" })).toBeInTheDocument();
  });

  it.each([
    ["done", "No reply came back."],
    ["left_running", "Still running in T3 Code."],
  ] as const)("a %s hand-off with no reply says why in its conversation", async (state, line) => {
    const user = userEvent.setup();
    renderRow(
      <MessageRow message={message({ author_kind: "agent", body: "Done.", handoffs: [handoff({ state })] })} author={unknownPerson("onik97")} isOwn onEdit={noop} onDelete={noop} />,
    );

    await openSubAgents(user);
    await user.click(screen.getByRole("button", { name: /Review the auth module/ }));
    const dialog = await screen.findByRole("dialog", { name: "Review the auth module" });
    expect(within(dialog).getByRole("status")).toHaveTextContent(line);
  });

  it("opens a hand-off's conversation: the prompt it was given, its steps, then its reply", async () => {
    const user = userEvent.setup();
    const steps = [
      { kind: "tool_call" as const, call_id: "c-1", tool: "Shell", summary: "go test -race ./internal/auth/...", at: "2026-10-04T10:00:00Z" },
      { kind: "tool_call" as const, call_id: "c-2", tool: "Read", summary: '{"file_path":"internal/auth/refresh.go"}', at: "2026-10-04T10:00:05Z" },
    ];
    renderRow(
      <MessageRow
        message={message({ author_kind: "agent", body: "No races found.", handoffs: [handoff({ steps, reply: "The refresh holds the lock throughout." })] })}
        author={unknownPerson("onik97")}
        isOwn
        onEdit={noop}
        onDelete={noop}
      />,
    );

    expect(screen.getByRole("button", { name: "1 sub-agent, 1 done, 5s" })).toBeInTheDocument();
    await openSubAgents(user);
    await user.click(screen.getByRole("button", { name: /Review the auth module/ }));
    const dialog = await screen.findByRole("dialog", { name: "Review the auth module" });
    expect(within(dialog).getByText("Check the token refresh for races")).toBeInTheDocument();
    expect(within(dialog).getByText("The refresh holds the lock throughout.")).toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: /Worked for 5s/ }));
    expect(within(dialog).getByText("go test -race ./internal/auth/...")).toBeInTheDocument();
    expect(within(dialog).getByText("refresh.go")).toBeInTheDocument();
  });
});

// A touch screen has no hover, so a tap must focus the row; jsdom applies no stylesheet, so the reveal is read from the classes.
describe("MessageRow on a touch screen", () => {
  it.each([
    { name: "your own message", isOwn: true, continuation: false, overrides: {} },
    { name: "your own grouped message", isOwn: true, continuation: true, overrides: {} },
    { name: "someone else's grouped message", isOwn: false, continuation: true, overrides: { author_id: "u2" } },
    { name: "a bot's grouped post", isOwn: false, continuation: true, overrides: { author_kind: "bot" as AuthorKind, author_name: "CI" } },
  ])("a tap on $name focuses its row, which reveals its actions and time", async ({ isOwn, continuation, overrides }) => {
    const { container } = renderRow(
      <MemoryRouter>
        <MessageRow message={message(overrides)} author={unknownPerson("lena")} isOwn={isOwn} continuation={continuation} onEdit={noop} onDelete={noop} />
      </MemoryRouter>,
    );
    const row = container.querySelector<HTMLElement>('[data-slot="message"]');

    await userEvent.click(screen.getByText("hello"));

    expect(row).toHaveFocus();
    const hidden = [...(row?.querySelectorAll(".opacity-0") ?? [])];
    expect(hidden).toContain(screen.getByRole("button", { name: "Add reaction" }).parentElement);
    if (continuation) expect(hidden).toContain(container.querySelector("time")?.closest(".opacity-0"));
    for (const el of hidden) expect(el.className).toContain("[@media(hover:none)]:group-focus:opacity-100");
  });

  it("spaces the actions so their 44px hit areas don't overlap", () => {
    renderRow(<MessageRow message={message({})} author={unknownPerson("lena")} isOwn onEdit={noop} onDelete={noop} />);

    const react = screen.getByRole("button", { name: "Add reaction" });
    expect(react.parentElement?.className).toContain("pointer-coarse:gap-5");
    // The picker's trigger replaces the button's data-slot, so only the class gives it the hit area.
    expect(react.className).toContain("hit-area");
  });
});
