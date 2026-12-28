import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { LiveSocket } from "@nexul/client-core/liveSocket";

import { api } from "@/api/client";
import { DocDetail } from "@/components/doc/DocDetail";
import { getMeKey } from "@/hooks/AuthHooks";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import type { Doc } from "@/models/Doc";
import { renderWithClient, testClient } from "@/test/renderWithClient";
import { makeTrail } from "@/test/makeTrail";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  resolveWSBase: vi.fn(() => "ws://test"),
  errorMessage: vi.fn(),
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

const doc: Doc = {
  id: "doc-1",
  project_id: "p-1",
  folder_id: "f-main",
  title: "Storage Spine",
  body: "SQLite is the spine.",
  version: 2,
  archived: false,
  locked: false,
  created_by: "u-1",
  created_at: "2026-08-02T12:00:00Z",
  updated_at: "2026-08-02T12:00:00Z",
};

const framesOf = (socket: FakeSocket, type: string) =>
  socket.send.mock.calls
    .map((c) => JSON.parse(c[0] as string) as { type: string })
    .filter((f) => f.type === type);

// connect() defers by a tick (ws-25, see useCollabSession.ts) so StrictMode's
// throwaway instance never opens a real socket; tests must use flushConnect()
// (or advance fake timers) before FakeSocket's handlers apply.
const flushConnect = () => act(() => new Promise((r) => setTimeout(r, 0)));

const writer = ["docs:read", "docs:write"];

const noClarification = { rounds: [], running: false, closed: false, can_answer: true, can_close: false };

const LocationSpy = () => <p data-testid="location">{useLocation().search}</p>;

const renderDetailRaw = (socket: FakeSocket, shown: Doc = doc, permissions: string[] = writer, path = "/") => {
  const client = testClient();
  // Prime the profile cache (production warms it via OnboardingGate): the collab
  // session's `name` is a session-rebuilding dep, so it must be present on the first render.
  client.setQueryData([getMeKey], {
    user: { name: "Alice" },
    needs_owner_wizard: false,
    needs_first_login_wizard: false,
  });
  client.setQueryData([getMyRoleKey, "ws-1"], { role_name: "Member", permissions });
  return renderWithClient(
    <MemoryRouter initialEntries={[path]}>
      <LocationSpy />
      <DocDetail
        doc={shown}
        workspaceId="ws-1"
        wsFactory={() => socket}
        onCreateTicket={vi.fn()}
        onPermissions={vi.fn()}
        onArchive={vi.fn()}
        onRestore={vi.fn()}
      />
    </MemoryRouter>,
    client,
  );
};

const renderDetail = async (socket: FakeSocket, shown: Doc = doc, permissions: string[] = writer, path = "/") => {
  const result = renderDetailRaw(socket, shown, permissions, path);
  await flushConnect();
  return result;
};

const initFrame = JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] });

// The editor mounts once the room's replay lands; before it the body shows read-only.
const renderSynced = async (socket: FakeSocket = new FakeSocket(), shown: Doc = doc, permissions: string[] = writer, path = "/") => {
  const result = await renderDetail(socket, shown, permissions, path);
  socket.onopen?.({});
  act(() => socket.dispatch(initFrame));
  return result;
};

beforeEach(() => {
  useSessionStore.setState({ token: "token-1", isLoggedIn: true });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  // The collab display name comes from GET /api/auth/me (useFetchMe); PlaysMenu's
  // harness-readiness check needs a well-shaped presence map, the Watch control a
  // watcher list; every other GET here (tickets/mentions) stays empty.
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { data: { user: { name: "Alice" }, needs_owner_wizard: false, needs_first_login_wizard: false } };
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: writer } };
    if (url === "/api/permissions/explain") return { data: { effective: [] } };
    if (url === "/api/pairing/presence") return { data: { computers: {} } };
    if (url === "/api/pairing/resolve") return { data: { ok: false, reason: "unpaired" } };
    if (url === "/api/docs/doc-1/watchers") return { data: { watchers: [], watching: false } };
    if (url === "/api/docs/doc-1/clarification") return { data: noClarification };
    return { data: [] };
  });
  vi.mocked(api.post).mockResolvedValue({ data: { chips: [] } });
});

describe("DocDetail", () => {
  it("is live by default: no edit toggle, the page is the editor", async () => {
    await renderSynced();

    expect(screen.getByTestId("doc-title-input")).toHaveValue("Storage Spine");
    expect(await screen.findByLabelText("Body")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Edit" })).not.toBeInTheDocument();
  });

  it("joins the live edit session and announces presence", async () => {
    const socket = new FakeSocket();
    await renderDetail(socket);
    socket.onopen?.({});

    expect(framesOf(socket, "hello")).toHaveLength(1);
    expect(framesOf(socket, "presence").length).toBeGreaterThan(0);
  });

  // Two editors opening a doc nobody had a live state for each seeded the empty room, so the body showed twice.
  it("seeds an empty room only once the server picks this editor", async () => {
    const socket = new FakeSocket();
    await renderDetail(socket);
    socket.onopen?.({});
    act(() => socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] })));
    expect(framesOf(socket, "update")).toHaveLength(0);

    act(() => socket.dispatch(JSON.stringify({ type: "seed", body: "SQLite is the spine." })));
    await waitFor(() => expect(framesOf(socket, "update")).toHaveLength(1));
  });

  it("commits nothing for opening a doc, then commits a body edit with the untouched title left empty", async () => {
    // Only the commit loop's interval is faked, so typing and the deferred connect() keep real timers.
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    try {
      const user = userEvent.setup();
      const socket = new FakeSocket();
      await renderDetail(socket);
      socket.onopen?.({});
      await act(async () => {
        socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }));
        socket.dispatch(JSON.stringify({ type: "seed", body: "SQLite is the spine." }));
      });
      await act(async () => {
        vi.advanceTimersByTime(6000);
      });
      expect(framesOf(socket, "commit")).toHaveLength(0);

      await user.click(screen.getByLabelText("Body"));
      await user.keyboard("x");
      await act(async () => {
        vi.advanceTimersByTime(6000);
      });
      const commits = framesOf(socket, "commit") as unknown as { title?: string; body: string }[];
      expect(commits).toHaveLength(1);
      // An untouched title is omitted from commits ("" → unchanged), so this
      // client's mount-time title can never clobber a peer's rename.
      expect(commits[0]?.title ?? "").toBe("");
      expect(commits[0]?.body).toContain("SQLite is the spine.");
    } finally {
      vi.useRealTimers();
    }
  });

  it("flattens a pasted multi-line title to one line, and Shift+Enter adds no line break", async () => {
    const user = userEvent.setup();
    const socket = new FakeSocket();
    await renderDetail(socket);
    socket.onopen?.({});

    const title = screen.getByTestId("doc-title-input");
    await user.clear(title);
    await user.click(title);
    await user.paste("First line\nSecond line");

    expect(title).toHaveValue("First line Second line");

    await user.keyboard("{Shift>}{Enter}{/Shift}");
    expect(title).toHaveValue("First line Second line");
  });

  it("Enter commits the rename immediately, carrying the typed title", async () => {
    const user = userEvent.setup();
    const socket = new FakeSocket();
    await renderDetail(socket);
    socket.onopen?.({});
    await act(async () => {
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }));
    });

    const title = screen.getByTestId("doc-title-input");
    await user.clear(title);
    await user.type(title, "Renamed by me{Enter}");

    const commits = framesOf(socket, "commit") as unknown as { title?: string }[];
    expect(commits.length).toBeGreaterThan(0);
    expect(commits.at(-1)?.title).toBe("Renamed by me");
  });

  it("applies a peer's rename from the commit relay", async () => {
    const socket = new FakeSocket();
    await renderDetail(socket);
    socket.onopen?.({});
    await act(async () => {
      socket.dispatch(JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }));
      socket.dispatch(JSON.stringify({ type: "commit", from: "bob", seq: 2, title: "Renamed by peer" }));
    });

    expect(screen.getByTestId("doc-title-input")).toHaveValue("Renamed by peer");
  });

  it("shows presence avatars for remote participants", async () => {
    const socket = new FakeSocket();
    await renderDetail(socket);
    socket.onopen?.({});

    const { Awareness, encodeAwarenessUpdate } = await import("y-protocols/awareness");
    const { Doc } = await import("yjs");
    const remote = new Awareness(new Doc());
    remote.clientID = 42;
    // Set twice: y-protocols skips a client's very first state (clock 0).
    remote.setLocalState({ user: { name: "Bob", color: "#3b82f6", activity: "editing" } });
    remote.setLocalState({ user: { name: "Bob", color: "#3b82f6", activity: "editing" } });
    socket.dispatch(
      JSON.stringify({
        type: "presence",
        from: "bob",
        client_id: 42,
        payload: btoa(String.fromCharCode(...encodeAwarenessUpdate(remote, [42]))),
      }),
    );

    expect(await screen.findByLabelText("Bob editing")).toBeInTheDocument();
  });

  it("offers the conflict fallback on an unresolvable update", async () => {
    const user = userEvent.setup();
    const socket = new FakeSocket();
    await renderDetail(socket);
    socket.onopen?.({});

    socket.dispatch(
      JSON.stringify({ type: "update", from: "bob", seq: 1, payload: btoa("\u0009\u0009\u0009") }),
    );

    expect(await screen.findByRole("alert")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Use server version" }));
    // The reset remounts a fresh session over the same test socket; the new provider
    // connects once its deferred connect()'s tick passes, so opening the socket again
    // announces a brand-new Y client.
    await flushConnect();
    socket.onopen?.({});
    const hellos = framesOf(socket, "hello");
    expect(hellos.length).toBeGreaterThanOrEqual(2);
    const ids = new Set(hellos.map((h) => (h as unknown as { client_id: number }).client_id));
    expect(ids.size).toBe(2);
  });

  it("shows the doc's Trail section for a caller with docs:thread", async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/auth/me") return { data: { user: { name: "Alice" }, needs_owner_wizard: false, needs_first_login_wizard: false } };
      if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: ["docs:thread"] } };
      if (url === "/api/permissions/explain") return { data: { effective: [] } };
    if (url === "/api/pairing/presence") return { data: { computers: {} } };
      if (url === "/api/pairing/resolve") return { data: { ok: false, reason: "unpaired" } };
      if (url === "/api/docs/doc-1/watchers") return { data: { watchers: [], watching: false } };
      if (url === "/api/docs/doc-1/clarification") return { data: noClarification };
      if (url === "/api/plays/runs") {
        return {
          data: [
            makeTrail({
              id: "tr-1",
              workspace_id: "ws-1",
              play_id: "play-doc",
              play_label: "To tickets via AI",
              target_type: "doc",
              target_id: "doc-1",
              project_id: "p-1",
              conversation_id: "c-1",
              starter_id: "u-1",
              state: "done",
              ended_at: "2026-09-17T10:01:00Z",
            }),
          ],
        };
      }
      return { data: [] };
    });
    const socket = new FakeSocket();
    await renderDetail(socket);

    // The rail and the below-article placement both mount (CSS shows one), so the heading appears twice.
    expect((await screen.findAllByRole("heading", { name: "Trail" })).length).toBeGreaterThan(0);
    expect(api.get).toHaveBeenCalledWith("/api/plays/runs", { params: { target_type: "doc", target_id: "doc-1", steps: "last" } });
  });

  it("renders a locked doc read-only with no edit session, and a holder of docs:lock can unlock it", async () => {
    const user = userEvent.setup();
    const defaultGet = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) =>
      url === "/api/workspaces/ws-1/me"
        ? { data: { role_name: "Member", permissions: ["docs:read", "docs:lock"] } }
        : defaultGet!(url),
    );
    vi.mocked(api.post).mockResolvedValue({ data: { ...doc, locked: false } });
    const socket = new FakeSocket();
    await renderDetail(socket, { ...doc, locked: true });

    expect(screen.getByRole("heading", { name: "Storage Spine" })).toBeInTheDocument();
    expect(screen.queryByTestId("doc-title-input")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Body")).not.toBeInTheDocument();
    expect(socket.send).not.toHaveBeenCalled();
    expect(screen.getByRole("img", { name: "Locked" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Doc actions" }));
    await user.click(await screen.findByRole("button", { name: "Unlock" }));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/docs/doc-1/unlock"));
  });

  // A role that holds docs:lock still can't on a doc whose own rule denies it, and the page asks the server once.
  it("locks Unlock with the doc's rule sentence when a rule on this doc denies it", async () => {
    const user = userEvent.setup();
    const sentence = "Denied on doc Storage Spine for role Member";
    const defaultGet = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/workspaces/ws-1/me") {
        return { data: { role_name: "Member", permissions: ["docs:read", "docs:lock"], show_locked_actions: true } };
      }
      if (url === "/api/permissions/explain") return { data: { effective: [{ action: "docs:lock", allowed: false, source: { sentence } }] } };
      return defaultGet!(url);
    });
    await renderDetail(new FakeSocket(), { ...doc, locked: true });
    const explains = () => vi.mocked(api.get).mock.calls.filter(([url]) => url === "/api/permissions/explain");
    await waitFor(() => expect(explains()).toHaveLength(1));

    await user.click(screen.getByRole("button", { name: "Doc actions" }));
    const unlock = await screen.findByRole("button", { name: "Unlock" });
    await waitFor(() => expect(unlock).toHaveAttribute("aria-disabled", "true"));
    await user.hover(unlock);
    expect((await screen.findAllByText(sentence)).length).toBeGreaterThan(0);
    await user.click(unlock);
    expect(api.post).not.toHaveBeenCalledWith("/api/docs/doc-1/unlock");
  });

  it("shows a writer without docs:lock that the doc is locked, with no way to unlock it", async () => {
    const user = userEvent.setup();
    const defaultGet = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) =>
      url === "/api/workspaces/ws-1/me"
        ? { data: { role_name: "Member", permissions: ["docs:read", "docs:write"] } }
        : defaultGet!(url),
    );
    await renderDetail(new FakeSocket(), { ...doc, locked: true });

    expect(await screen.findByRole("img", { name: "Locked" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Doc actions" }));
    expect(screen.queryByRole("button", { name: "Unlock" })).not.toBeInTheDocument();
  });

  it("opens a text with a part it doesn't know to read, says why, and joins no session that could save it", async () => {
    const socket = new FakeSocket();
    await renderDetail(socket, { ...doc, body: JSON.stringify({ type: "doc", content: [{ type: "callout", attrs: { by: "alice@example.com" }, content: [{ type: "paragraph", content: [{ type: "text", text: "from a newer version" }] }] }] }) });
    socket.onopen?.({});

    expect(await screen.findByText("from a newer version")).toBeInTheDocument();
    expect(screen.getByText(/This version of Nexul can't edit this text/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Body")).not.toBeInTheDocument();
    expect(socket.send).not.toHaveBeenCalled();
  });

  it("shows a reader without docs:write the body read-only, with no edit session the server would refuse", async () => {
    const reader = ["docs:read"];
    const defaultGet = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) =>
      url === "/api/workspaces/ws-1/me" ? { data: { role_name: "Member", permissions: reader } } : defaultGet!(url),
    );
    const socket = new FakeSocket();
    await renderDetail(socket, doc, reader);

    expect(await screen.findByText("SQLite is the spine.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Storage Spine" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Body")).not.toBeInTheDocument();
    expect(socket.send).not.toHaveBeenCalled();
  });

  it("hides the Doc | Questions switch on a doc with no clarification for someone who can't start one", async () => {
    await renderSynced();

    expect(await screen.findByLabelText("Body")).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Doc views" })).not.toBeInTheDocument();
  });

  it("opens on the Questions view while questions wait, counting them on the switch, and switches back to the doc", async () => {
    const user = userEvent.setup();
    const question = {
      id: "q1", doc_id: "doc-1", round: 1, position: 1, question: "Who books the van?", why: "", options: [],
      multi_select: false, selected: [], text: "", skipped: false,
    };
    const clarification = {
      rounds: [{ doc_id: "doc-1", round: 1, started_by: "u-2", trail_id: "tr-1", started_at: "", running: false,
        anything_else: "", anything_else_reply: "", questions: [question] }],
      running: false, closed: false, can_answer: true, can_close: false,
    };
    const defaultGet = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) =>
      url === "/api/docs/doc-1/clarification" ? { data: clarification } : defaultGet!(url),
    );
    await renderSynced();

    expect(await screen.findByRole("radio", { name: "Questions, 1 waiting" })).toBeChecked();
    expect(await screen.findByText("Who books the van?")).toBeInTheDocument();

    // Answering the last question keeps the Questions view, now counting none.
    const answered = { ...question, text: "The front desk", answered_at: "2026-10-04T10:00:00Z" };
    const answeredRound = { ...clarification.rounds[0]!, questions: [answered] };
    vi.mocked(api.get).mockImplementation(async (url: string) =>
      url === "/api/docs/doc-1/clarification" ? { data: { ...clarification, rounds: [answeredRound] } } : defaultGet!(url),
    );
    vi.mocked(api.put).mockResolvedValue({ data: answered });
    await user.type(screen.getByRole("textbox", { name: "Your answer" }), "The front desk");
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(await screen.findByRole("radio", { name: "Questions" })).toBeChecked();
    expect(screen.getByText("Who books the van?")).toBeInTheDocument();

    await user.click(screen.getByRole("radio", { name: "Doc" }));
    expect(screen.queryByText("Who books the van?")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Body")).toBeVisible();
  });

  const ticket = (n: number, title: string, status: string) => ({
    id: `t-${n}`, project_id: "p-1", number: n, title, body: "", status, doc_id: "doc-1", position: 0,
    created_at: "2026-08-02T12:00:00Z", updated_at: "2026-08-02T12:00:00Z",
  });

  const withTickets = (permissions: string[] = writer) => {
    const defaultGet = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions } };
      if (url === "/api/tickets") return { data: [ticket(1, "Write migrations", "s-done"), ticket(2, "Wire FTS", "s-open")] };
      if (url === "/api/statuses") return { data: [{ id: "s-open", name: "Open", kind: "backlog", icon: "" }, { id: "s-done", name: "Done", kind: "done", icon: "" }] };
      if (url === "/api/projects/p-1") return { data: { id: "p-1", name: "Atlas", prefix: "ATL" } };
      return defaultGet!(url);
    });
  };

  it("opens the Tickets view the URL names, one link per ticket under the done count, and keeps the next pick in the URL", async () => {
    const user = userEvent.setup();
    withTickets();
    await renderSynced(new FakeSocket(), doc, writer, "/?view=tickets");

    expect(await screen.findByRole("radio", { name: "Tickets, 2" })).toBeChecked();
    const view = screen.getByRole("region", { name: "Tickets" });
    await waitFor(() => expect(view).toHaveTextContent(/2\s*tickets\s*·\s*1\s*done/));
    expect(await within(view).findByRole("link", { name: /ATL-1\s*Write migrations/ })).toHaveAttribute("href", expect.stringContaining("/tickets/ATL-1"));
    expect(within(view).getByRole("link", { name: /ATL-2\s*Wire FTS/ })).toBeInTheDocument();
    expect(screen.getByLabelText("Body")).not.toBeVisible();

    await user.click(screen.getByRole("radio", { name: "Doc" }));
    expect(screen.getByTestId("location")).toHaveTextContent("?view=doc");
    expect(screen.queryByRole("region", { name: "Tickets" })).not.toBeInTheDocument();
    expect(screen.getByLabelText("Body")).toBeVisible();
  });

  it("keeps the … menu to its actions, each named, however many tickets the doc has", async () => {
    const user = userEvent.setup();
    const everything = [...writer, "tickets:write", "permissions:write", "docs:lock"];
    withTickets(everything);
    await renderDetail(new FakeSocket(), doc, everything);
    await screen.findByRole("radio", { name: "Tickets, 2" });

    await user.click(screen.getByRole("button", { name: "Doc actions" }));
    const menu = await screen.findByRole("dialog");
    expect(within(menu).getAllByRole("button").map((b) => b.textContent)).toEqual([
      "Create ticket from this doc", "Report a problem", "History", "Share link…", "Permissions…", "Lock", "Archive",
    ]);
    expect(within(menu).queryByText("Write migrations")).not.toBeInTheDocument();
  });

  it("hides the Trail section for a caller without docs:thread", async () => {
    const socket = new FakeSocket();
    await renderDetail(socket);

    expect(screen.queryByRole("heading", { name: "Trail" })).not.toBeInTheDocument();
  });
});
