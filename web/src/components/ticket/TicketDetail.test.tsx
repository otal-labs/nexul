import { QueryClient } from "@tanstack/react-query";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { LiveSocket } from "@nexul/client-core/liveSocket";

import { TicketDetail } from "@/components/ticket/TicketDetail";
import { getMeKey } from "@/hooks/AuthHooks";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import type { Project } from "@/models/Project";
import { TicketStatus, type Ticket } from "@/models/Ticket";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";
import { makeTicket } from "@/test/makeTicket";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn().mockResolvedValue({ data: [] }), post: vi.fn().mockResolvedValue({ data: [] }) },
  resolveWSBase: vi.fn(() => "ws://test"),
  errorMessage: vi.fn(() => "error"),
}));

class FakeSocket implements LiveSocket {
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  send = vi.fn();
  close = vi.fn();
  dispatch(raw: string) {
    this.onmessage?.({ data: raw });
  }
}

const commitsOf = (socket: FakeSocket) =>
  socket.send.mock.calls
    .map((c) => JSON.parse(c[0] as string) as { type: string; title?: string })
    .filter((f) => f.type === "commit");

const framesOf = (socket: FakeSocket, type: string) =>
  socket.send.mock.calls.map((c) => c[0] as string).filter((raw) => (JSON.parse(raw) as { type: string }).type === type);

const writer = ["tickets:read", "tickets:write"];
const reader = ["tickets:read"];

const renderDetail = async (ticket: Ticket, opts: { project?: Project; permissions?: string[]; user?: Record<string, string> } = {}) => {
  const socket = new FakeSocket();
  const urls: string[] = [];
  // Primed queries never refetch, so the blanket api mock cannot clobber the role or profile.
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData([getMeKey], { user: opts.user ?? { name: "Alice" }, needs_owner_wizard: false, needs_first_login_wizard: false });
  client.setQueryData([getMyRoleKey, "ws-1"], { role_name: "Member", permissions: opts.permissions ?? reader });
  const result = renderWithClient(
    <MemoryRouter>
      <TicketDetail
        ticket={ticket}
        workspaceId="ws-1"
        {...(opts.project ? { project: opts.project } : {})}
        wsFactory={(url) => {
          urls.push(url);
          return socket;
        }}
      />
    </MemoryRouter>,
    client,
  );
  // connect() defers a tick so StrictMode's throwaway session never opens a socket.
  await act(() => new Promise((r) => setTimeout(r, 0)));
  return { ...result, socket, urls };
};

beforeEach(() => {
  useSessionStore.setState({ token: "token-1", isLoggedIn: true });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

const ticket: Ticket = makeTicket({
  id: "t-1",
  project_id: "p-1",
  title: "Write migrations",
  body: "Add the migration runner.",
  status: TicketStatus.InProgress,
  number: 1,
  doc_id: "doc-1",
  developer: "oscar",
});

const project: Project = {
  id: "p-1",
  name: "Backend",
  prefix: "BE",
  position: 0,
  icon: "",
  tests_location: "",
  workspace_id: "ws-1",
  setup: { finished: true, steps: {} },
  created_at: "",
  updated_at: "",
};

describe("TicketDetail", () => {
  it("shows a reader the static title and body and opens no live room", async () => {
    const { urls } = await renderDetail(ticket);
    expect(screen.getByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    expect(await screen.findByText("Add the migration runner.")).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Ticket title" })).not.toBeInTheDocument();
    expect(urls).toHaveLength(0);
  });

  it("opens a text with a part it doesn't know to read, says why, and opens no live room", async () => {
    const { urls } = await renderDetail({ ...ticket, body: JSON.stringify({ type: "doc", content: [{ type: "callout", attrs: { by: "alice@example.com" }, content: [{ type: "paragraph", content: [{ type: "text", text: "from a newer version" }] }] }] }) }, { permissions: writer });
    expect(await screen.findByText("from a newer version")).toBeInTheDocument();
    expect(screen.getByText(/This version of Nexul can't edit this text/)).toBeInTheDocument();
    expect(urls).toHaveLength(0);
  });

  it("falls back to the raw ticket id when no project is provided", async () => {
    await renderDetail(ticket);
    expect(screen.getByText("t-1")).toBeInTheDocument();
  });

  it("renders PREFIX-number instead of the raw id when a project is provided", async () => {
    await renderDetail(ticket, { project });
    expect(screen.getByText("BE-1")).toBeInTheDocument();
    expect(screen.queryByText("t-1")).not.toBeInTheDocument();
  });

  it("edits a writer's ticket live in its own room, with no Save button", async () => {
    const { urls, socket } = await renderDetail(ticket, { permissions: writer });
    socket.onopen?.({});
    await act(async () => {
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }));
    });
    expect(urls[0]).toContain("/ws/collab/tickets/t-1?mode=edit");
    expect(screen.getByRole("textbox", { name: "Ticket title" })).toHaveValue("Write migrations");
    // The e2e suite finds tickets by heading name, so the <h1> takes its name from the input's value.
    expect(screen.getByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    expect(await screen.findByLabelText("Ticket description")).toBeInTheDocument();
    expect(await screen.findByText("live")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /save/i })).not.toBeInTheDocument();
  });

  it("shows the saved body read-only until the room's replay lands, so nothing typed merges over it", async () => {
    const { socket } = await renderDetail(ticket, { permissions: writer });
    socket.onopen?.({});
    expect(await screen.findByText("Add the migration runner.")).toBeInTheDocument();
    expect(screen.queryByLabelText("Ticket description")).not.toBeInTheDocument();

    await act(async () => {
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }));
      socket.dispatch(JSON.stringify({ type: "seed", body: "Add the runner an agent wrote since." }));
    });
    const editor = await screen.findByLabelText("Ticket description");
    expect(editor).toHaveAttribute("contenteditable", "true");
    // The page's own copy may be from before a write it has not heard of, which its next save would undo.
    await waitFor(() => expect(editor).toHaveTextContent("Add the runner an agent wrote since."));
  });

  it("loads the page's own copy when an older server says to seed without a text", async () => {
    const { socket } = await renderDetail(ticket, { permissions: writer });
    socket.onopen?.({});
    await act(async () => {
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [], seeds: true }));
      socket.dispatch(JSON.stringify({ type: "seed" }));
    });
    const editor = await screen.findByLabelText("Ticket description");
    await waitFor(() => expect(editor).toHaveTextContent("Add the migration runner."));
  });

  it("stays blank when the saved text is", async () => {
    const { socket } = await renderDetail(ticket, { permissions: writer });
    socket.onopen?.({});
    await act(async () => {
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [], seeds: true, unseeded: true }));
      socket.dispatch(JSON.stringify({ type: "seed" }));
    });
    const editor = await screen.findByLabelText("Ticket description");
    await new Promise((r) => setTimeout(r, 100));
    expect(editor).not.toHaveTextContent("Add the migration runner.");
  });

  it("Enter commits the rename as one line, carrying the typed title", async () => {
    const user = userEvent.setup();
    const { socket } = await renderDetail(ticket, { permissions: writer });
    socket.onopen?.({});
    await act(async () => {
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }));
    });

    const title = screen.getByRole("textbox", { name: "Ticket title" });
    await user.clear(title);
    await user.click(title);
    await user.paste("First line\nSecond line");
    await user.keyboard("{Enter}");

    expect(title).toHaveValue("First line Second line");
    expect(commitsOf(socket).at(-1)?.title).toBe("First line Second line");
  });

  it("keeps the caret's presence frame small when the editor has an uploaded picture, since it is re-sent on every keystroke", async () => {
    const picture = `data:image/webp;base64,${"A".repeat(32_000)}`;
    const user = { id: "u-alice", login: "alice", name: "Alice", avatar_url: "", avatar_override_url: picture };
    const { socket } = await renderDetail(ticket, { permissions: writer, user });
    await act(async () => socket.onopen?.({}));

    const presence = framesOf(socket, "presence");
    expect(presence.length).toBeGreaterThan(0);
    for (const raw of presence) expect(raw.length).toBeLessThan(1_000);
  });
});
