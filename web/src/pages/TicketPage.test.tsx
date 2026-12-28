import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { MemoryRouter, Route, Routes } from "react-router";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ticketMoveRequest } from "@/api/ticketMoveRequest";
import { EmbeddedCrumbsContext } from "@/hooks/useEmbeddedCrumbs";
import { TicketPage } from "@/pages/TicketPage";
import { usePlayRunStore } from "@/stores/playRunStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { memberWho, settle, withOwner as asOwner } from "@/test/viewer";

// Every read here falls back to [], which no evidence or visual check read answers; null is what a server without the block returns.
const withOwner = (get: (url: string) => unknown) =>
  asOwner((url: string) => (/\/(evidence|visual)$/.test(url) ? Promise.resolve({ data: null }) : get(url)));

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
  resolveWSBase: () => "ws://test",
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const renderPage = (entry = "/tickets/t-1", embeddedTicketId?: string, inInbox = false) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <EmbeddedCrumbsContext.Provider value={inInbox ? [] : undefined}>
        <MemoryRouter initialEntries={[entry]}>
          <Routes>
            <Route path="/tickets/:ticketId/:tab?" element={<TicketPage {...(embeddedTicketId ? { ticketId: embeddedTicketId } : {})} />} />
            <Route path="/acme/board/:token" element={<p>Board page</p>} />
          </Routes>
        </MemoryRouter>
      </EmbeddedCrumbsContext.Provider>
    </QueryClientProvider>,
  );
};

const ticketData = {
  id: "t-1",
  project_id: "p-1",
  category_id: "",
  type_id: "ticket-type-task",
  title: "Write migrations",
  body: "Add the runner.",
  status: "st-progress",
  number: 7,
  doc_id: "doc-1",
  developer: "",
  tester: "",
  reporter: { kind: "user", login: "oscar" },
  labels: [],
  created_at: "2026-08-02T12:00:00Z",
  updated_at: "2026-08-02T12:00:00Z",
};

const projectData = [
  { id: "p-1", name: "Backend", prefix: "BE", position: 0, created_at: "", updated_at: "" },
  { id: "p-2", name: "Frontend", prefix: "FE", position: 1, created_at: "", updated_at: "" },
];

const statusData = [
  { id: "st-backlog", name: "Backlog", kind: "backlog", icon: "", position: 0 },
  { id: "st-progress", name: "In progress", kind: "progress", icon: "", position: 0 },
  { id: "st-done", name: "Shipped", kind: "done", icon: "CircleCheckBig", position: 0 },
];

const reviewData = [
  {
    id: "r-1",
    pr_number: 42,
    repo: "acme/app",
    ticket_id: "t-1",
    doc_id: "",
    status: "approved",
    reviewer: "alice",
    created_at: "2026-08-02T12:00:00Z",
  },
];

// Without an override the viewer is an Owner; an override for the permission read puts a member in their place.
const mockTicket = (overrides: Record<string, unknown> = {}) => {
  const read = withOwner((url: string) => {
    if (url === "/api/tickets/t-1") return Promise.resolve({ data: ticketData });
    if (url.startsWith("/api/projects")) return Promise.resolve({ data: projectData });
    if (url === "/api/statuses") return Promise.resolve({ data: statusData });
    if (url === "/api/tickets/t-1/links") return Promise.resolve({ data: { prs: [], branches: [] } });
    if (url === "/api/tickets/t-1/ticket-links") return Promise.resolve({ data: { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [], blocks: [], blocked: false, parent: null, children: [] } });
    if (url === "/api/chat/tickets/t-1/notes") return Promise.resolve({ data: { conversation_id: "", notes: [] } });
    return Promise.resolve({ data: [] });
  });
  return vi.mocked(api.get).mockImplementation((url: string) => (url in overrides ? Promise.resolve({ data: overrides[url] }) : read(url)));
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.patch).mockReset();
  vi.mocked(api.post).mockReset();
});

describe("TicketPage", () => {
  it.each([
    ["shows", ["repos:read", "repos:code"]],
    ["leaves out", ["repos:read"]],
  ])("%s the Changes tab for a member holding %j, and asks for the diff only when it is shown", async (what, held) => {
    mockTicket({
      "/api/workspaces/ws-1/me": memberWho(["tickets:read", ...held], false),
      "/api/tickets/t-1/links": { prs: [{ owner: "acme", repo: "app", number: 7, title: "Fix login", sha: "abc1234", state: "open" }], branches: [] },
      "/api/repos/acme/app/prs/7/diff": { head_sha: "abc1234", files: [] },
      "/api/chat/tickets/t-1/line-comments": { conversation_id: "", comments: [] },
    });
    renderPage("/tickets/t-1/changes");
    await screen.findByRole("tab", { name: "Thread" });
    await screen.findByText("Fix login");
    await settle();
    const shown = what === "shows";
    expect(screen.queryAllByRole("tab", { name: "Changes" })).toHaveLength(shown ? 1 : 0);
    expect(vi.mocked(api.get).mock.calls.some(([url]) => url === "/api/repos/acme/app/prs/7/diff")).toBe(shown);
  });

  it("has a comment half written on a line again after a look at another tab", async () => {
    mockTicket({
      "/api/tickets/t-1/links": { prs: [{ owner: "acme", repo: "app", number: 7, title: "Fix login", sha: "abc1234", state: "open" }], branches: [] },
      "/api/repos/acme/app/prs/7/diff": { head_sha: "abc1234", files: [{ path: "app.ts", status: "added", additions: 1, deletions: 0, patch: "@@ -0,0 +1 @@\n+const a = 1;" }] },
      "/api/chat/tickets/t-1/line-comments": { conversation_id: "", comments: [] },
    });
    const user = userEvent.setup();
    renderPage("/tickets/t-1/changes");
    await user.click(await screen.findByRole("button", { name: "Comment on line 1" }));
    await user.type(screen.getByLabelText("Your comment on line 1"), "Half a thou");
    await user.click(screen.getByRole("tab", { name: "Ticket" }));
    expect(screen.queryByLabelText("Your comment on line 1")).not.toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Changes" }));
    expect(await screen.findByLabelText("Your comment on line 1")).toHaveValue("Half a thou");
  });

  it("renders the ticket with its PREFIX-number id and moves its status from the status control", async () => {
    const user = userEvent.setup();
    mockTicket();
    vi.mocked(api.patch).mockResolvedValue({ data: { ...ticketData, status: "st-done" } });
    renderPage();
    expect(await screen.findByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    expect(screen.getByText("BE-7")).toBeInTheDocument();

    await user.click(await screen.findByRole("button", { name: "Status: In progress" }));
    await user.click(await screen.findByRole("button", { name: "Shipped" }));
    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/status", { status: "st-done" }, ticketMoveRequest);
    expect(await screen.findByText("No branches or PRs linked yet.")).toBeInTheDocument();
  });

  it("shows linked pull requests and their review status", async () => {
    vi.mocked(api.get).mockImplementation(withOwner((url: string) => {
      if (url === "/api/tickets/t-1") return Promise.resolve({ data: ticketData });
      if (url === "/api/tickets/t-1/links") return Promise.resolve({ data: { prs: [], branches: [] } });
      if (url === "/api/tickets/t-1/ticket-links") return Promise.resolve({ data: { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [], blocks: [], blocked: false, parent: null, children: [] } });
      if (url === "/api/reviews") return Promise.resolve({ data: reviewData });
      if (url === "/api/chat/tickets/t-1/notes") return Promise.resolve({ data: { conversation_id: "", notes: [] } });
      if (url === "/api/tickets/labels") return Promise.resolve({ data: [] });
      if (url === "/api/ticket-types") return Promise.resolve({ data: [] });
      if (url.startsWith("/api/projects")) return Promise.resolve({ data: projectData });
      return Promise.resolve({ data: [] });
    }));
    renderPage();
    expect(await screen.findByText("acme/app#42")).toBeInTheDocument();
    expect(screen.getByText("approved")).toBeInTheDocument();
    expect(screen.getByText("by alice")).toBeInTheDocument();
  });

  it("resolves a /tickets/PREFIX-NUMBER url to the same ticket as its uuid url, reading only that ticket", async () => {
    vi.mocked(api.get).mockImplementation(withOwner((url: string) => {
      if (url === "/api/tickets") return Promise.resolve({ data: [ticketData] });
      if (url === "/api/tickets/BE-7") return Promise.resolve({ data: ticketData });
      if (url === "/api/tickets/t-1") return Promise.resolve({ data: ticketData });
      if (url === "/api/tickets/t-1/links") return Promise.resolve({ data: { prs: [], branches: [] } });
      if (url === "/api/tickets/t-1/ticket-links") return Promise.resolve({ data: { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [], blocks: [], blocked: false, parent: null, children: [] } });
      if (url.startsWith("/api/projects")) return Promise.resolve({ data: projectData });
      return Promise.resolve({ data: [] });
    }));
    renderPage("/tickets/BE-7");
    expect(await screen.findByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    expect(screen.getByText("BE-7")).toBeInTheDocument();
    const reads = vi.mocked(api.get).mock.calls.map(([url]) => url);
    expect(api.get).toHaveBeenCalledWith("/api/tickets/BE-7", { params: { workspace: "ws-1" } });
    expect(reads).not.toContain("/api/tickets");
  });

  it("shows not-found for a key that matches no ticket", async () => {
    vi.mocked(api.get).mockImplementation(withOwner((url: string) => {
      if (url === "/api/tickets/BE-999") return Promise.reject(Object.assign(new Error("not found"), { response: { status: 404 } }));
      if (url.startsWith("/api/projects")) return Promise.resolve({ data: projectData });
      return Promise.resolve({ data: [] });
    }));
    renderPage("/tickets/BE-999");
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
  });

  it("shows the shared error display", async () => {
    vi.mocked(api.get).mockRejectedValue(new Error("boom"));
    renderPage();
    expect(await screen.findByText("boom")).toBeInTheDocument();
  });
});

describe("TicketPage sections", () => {
  it("drops the Thread and the Trail without a workspace", async () => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "" });
    mockTicket();
    renderPage();

    expect(await screen.findByText("No bugs reported.")).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Thread" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Trail" })).not.toBeInTheDocument();
  });

  it("opens on the Ticket tab, its description beside a rail whose every section says something when empty", async () => {
    mockTicket();
    renderPage();

    expect(await screen.findByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Ticket" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText("Add the runner.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Start thread" })).not.toBeInTheDocument();
    expect(await screen.findByText("Pass and Fail show in a testing column.")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Source" })).toBeInTheDocument();
    expect(await screen.findByText("No bugs reported.")).toBeInTheDocument();
    expect(await screen.findByText("No play runs yet.")).toBeInTheDocument();
  });

  it("loads the body into the live room from the Thread tab, where the page may be the one the server picks for it", async () => {
    const frames: { type: string }[] = [];
    const room: { onopen?: () => void; onmessage?: (event: { data: string }) => void } = {};
    vi.stubGlobal("WebSocket", function WebSocket() {
      return Object.assign(room, { send: (raw: string) => frames.push(JSON.parse(raw) as { type: string }), close: vi.fn() });
    });
    useSessionStore.setState({ token: "token-1", isLoggedIn: true });
    mockTicket();
    vi.mocked(api.post).mockImplementation((url: string) =>
      Promise.resolve({ data: url === "/api/auth/socket-tickets" ? { ticket: "wst_1" } : { id: "c-1", kind: "thread", ticket_id: "t-1" } }));
    renderPage("/tickets/t-1/thread");
    await waitFor(() => expect(room.onopen).toBeDefined());
    await act(async () => {
      room.onopen?.();
      room.onmessage?.({ data: JSON.stringify({ type: "init", seq: 0, snapshot: null, updates: [], presence: [] }) });
      room.onmessage?.({ data: JSON.stringify({ type: "seed", body: "Add the runner." }) });
    });
    await waitFor(() => expect(frames.map((f) => f.type)).toContain("update"));
    expect(screen.getByRole("textbox", { name: "Ticket description", hidden: true })).toHaveTextContent("Add the runner.");
    expect(screen.queryByRole("textbox", { name: "Ticket description" })).not.toBeInTheDocument();
    useSessionStore.setState({ token: null, isLoggedIn: false });
    vi.unstubAllGlobals();
  });

  it("shows the thread on its own tab, which a link opens straight to, in place of the description with the rail beside it", async () => {
    const user = userEvent.setup();
    mockTicket();
    const page = renderPage();
    await user.click(await screen.findByRole("tab", { name: "Thread" }));
    expect(await screen.findByRole("button", { name: "Start thread" })).toBeInTheDocument();
    expect(screen.getByText("Add the runner.")).not.toBeVisible();
    expect(screen.getByText("No bugs reported.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    page.unmount();

    renderPage("/tickets/t-1/thread");
    expect(await screen.findByRole("tab", { name: "Thread" })).toHaveAttribute("aria-selected", "true");
    expect(await screen.findByRole("button", { name: "Start thread" })).toBeInTheDocument();
  });

  it("marks the Thread tab while the ticket's run waits on an answer, and clears it once the run goes on", async () => {
    usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
    mockTicket({ "/api/plays/runs/active": { active: { "t-1": "tr-1" }, waiting: { "t-1": "tr-1" } } });
    renderPage();

    expect(await screen.findByRole("tab", { name: "Thread, needs your answer" })).toBeInTheDocument();

    act(() =>
      usePlayRunStore.getState().applyFrame({
        trail_id: "tr-1", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "running", activity: null, ended_at: null, last_error: "",
      }),
    );
    expect(screen.getByRole("tab", { name: "Thread" })).toBeInTheDocument();
  });

  it("splits a ticket opened inside another page into the same Ticket and Thread tabs", async () => {
    const user = userEvent.setup();
    mockTicket();
    renderPage("/tickets/t-1", "t-1");
    expect(await screen.findByRole("tab", { name: "Ticket" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText("Add the runner.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Start thread" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Thread" }));
    expect(await screen.findByRole("button", { name: "Start thread" })).toBeInTheDocument();
    expect(screen.getByText("Add the runner.")).not.toBeVisible();
  });

  it("adds a Notes tab once the ticket has a note, opening the newest with every note in its rail", async () => {
    const user = userEvent.setup();
    const note = (id: string, body: string, file: string, at: string) => ({
      id, conversation_id: "c-1", author_id: "u-1", author_kind: "agent", body, mentions: null, attachment_id: file, created_at: at, updated_at: at,
    });
    mockTicket({
      "/api/workspaces/ws-1/me": { role_name: "Member", permissions: ["tickets:read"] },
      "/api/chat/tickets/t-1/notes": {
        conversation_id: "c-1",
        notes: [note("m-2", "Merged in PR #30", "f-2", "2026-10-20T14:11:00Z"), note("m-1", "Left the rollout plan", "f-1", "2026-10-19T09:00:00Z")],
      },
      "/api/attachments": [{ id: "f-2", name: "handoff.md", size: 900, content_type: "text/markdown" }, { id: "f-1", name: "rollout.md", size: 400, content_type: "text/markdown" }],
      "/api/attachments/f-2": "The slot now stores a time zone.",
      "/api/attachments/f-1": "Roll out region by region.",
    });
    renderPage();

    await user.click(await screen.findByRole("tab", { name: "Notes" }));
    expect(await screen.findByRole("heading", { name: "Merged in PR #30" })).toBeInTheDocument();
    expect(await screen.findByText("The slot now stores a time zone.")).toBeInTheDocument();
    expect(screen.getByText("Add the runner.")).not.toBeVisible();

    const rail = screen.getByRole("region", { name: "Notes" });
    expect(within(rail).getByRole("button", { name: /handoff\.md/ })).toHaveAttribute("aria-current", "true");
    await user.click(within(rail).getByRole("button", { name: /rollout\.md/ }));
    expect(await screen.findByText("Roll out region by region.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Left the rollout plan" })).toBeInTheDocument();
  });

  it("has no Notes tab while the ticket has no note", async () => {
    mockTicket();
    renderPage();
    expect(await screen.findByRole("tab", { name: "Thread" })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Notes" })).not.toBeInTheDocument();
  });

  it.each([
    ["visual", "Visual", "Couldn't load the pictures."],
    ["notes", "Notes", "Couldn't load the notes."],
  ])("keeps the %s tab when its request fails, and says so there", async (path, tab, said) => {
    mockTicket();
    const get = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation((url, ...rest) => (url.endsWith(`/${path}`) ? Promise.reject(new Error("boom")) : get!(url, ...rest)));
    renderPage(`/tickets/t-1/${path}`);
    expect(await screen.findByRole("tab", { name: tab })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("alert")).toHaveTextContent(`${said}boom`);
  });

  it("marks the blockers still open in the header strip, never a done one", async () => {
    const linked = (id: string, number: number, done: boolean) => ({ id, project_id: "p-1", prefix: "BE", number, title: `Ticket ${number}`, status: "st-progress", done, finished: false });
    mockTicket({
      "/api/tickets/t-1/ticket-links": { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [linked("t-3", 3, false), linked("t-2", 2, true)], blocks: [], blocked: true, parent: null, children: [] },
    });
    renderPage();

    expect(await screen.findByRole("link", { name: "Blocked by BE-3" })).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "BE-2 Ticket 2" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Blocked by BE-2" })).not.toBeInTheDocument();
  });

  it("folds blockers past the first and pull requests past the second into a count that names them", async () => {
    const linked = (id: string, number: number) => ({ id, project_id: "p-1", prefix: "BE", number, title: `Ticket ${number}`, status: "st-progress", done: false, finished: false });
    const pr = (number: number) => ({ owner: "acme", repo: "api", number, title: `Change ${number}`, state: "open" });
    mockTicket({
      "/api/tickets/t-1/ticket-links": { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [linked("t-2", 2), linked("t-3", 3), linked("t-4", 4)], blocks: [], blocked: true, parent: null, children: [] },
      "/api/tickets/t-1/links": { prs: [pr(11), pr(12), pr(13)], branches: [] },
    });
    renderPage();

    expect(await screen.findByRole("link", { name: "Blocked by BE-2" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Blocked by BE-3" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "2 more blockers: BE-3, BE-4" })).toHaveTextContent("+2");
    expect(await screen.findByRole("button", { name: "1 more pull request: #13" })).toHaveTextContent("+1");
    // The rail lists every pull request; the strip adds a second chip for each of the first two only.
    expect(screen.getAllByRole("link", { name: "#12 Change 12, open" })).toHaveLength(2);
    expect(screen.getAllByRole("link", { name: "#13 Change 13, open" })).toHaveLength(1);
  });

  it("never opens a thread for the preview when the ticket has none", async () => {
    mockTicket();
    renderPage();

    expect(await screen.findByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    expect(await screen.findByText("No bugs reported.")).toBeInTheDocument();
    expect(api.post).not.toHaveBeenCalledWith("/api/chat/tickets/t-1/thread", expect.anything());
    expect(screen.queryByRole("link", { name: "Open thread" })).not.toBeInTheDocument();
  });

  it("shows the thread's three latest lines under the body in the thread's wording, never a fence's JSON", async () => {
    const message = (id: string, body: string, minute: number, author_kind = "user") => ({
      id, conversation_id: "c-1", author_id: "u-1", author_kind, body, mentions: null, created_at: `2026-08-02T12:0${minute}:00Z`, updated_at: "",
    });
    const question = "```nexul-question\n" + JSON.stringify({ request_id: "q-1", questions: [{ id: "a", text: "Which branch?", options: [] }] }) + "\n```";
    mockTicket({
      "/api/chat/tickets/thread-status": { "t-1": true },
      "/api/chat/conversations/c-1/messages": [
        message("m5", "Fifth", 5),
        message("m4", "The run failed", 4, "system"),
        message("m3", question, 3, "agent"),
        message("m2", "Second", 2),
        message("m1", "First", 1),
      ],
    });
    vi.mocked(api.post).mockResolvedValue({ data: { id: "c-1", workspace_id: "ws-1", kind: "thread", ticket_id: "t-1" } });
    renderPage();

    const preview = await screen.findByRole("region", { name: "Thread" });
    expect(await within(preview).findByText("Fifth")).toBeInTheDocument();
    expect(within(preview).getByText("The run failed")).toBeInTheDocument();
    expect(within(preview).getByText("Which branch?")).toBeInTheDocument();
    expect(within(preview).queryByText("Second")).not.toBeInTheDocument();
    expect(within(preview).queryByText(/nexul-question/)).not.toBeInTheDocument();
    expect(within(preview).getByRole("link", { name: "Open thread" })).toHaveAttribute("href", "/tickets/t-1/thread");
  });

  it("dates the header by the newest thread message that stands, when it is later than the ticket", async () => {
    const message = (id: string, minutesAgo: number, deleted = false) => ({
      id, conversation_id: "c-1", author_id: "u-1", author_kind: "user", body: id, mentions: null,
      created_at: new Date(Date.now() - minutesAgo * 60_000).toISOString(), updated_at: "", ...(deleted ? { deleted_at: new Date().toISOString() } : {}),
    });
    mockTicket({
      "/api/chat/tickets/thread-status": { "t-1": true },
      "/api/chat/conversations/c-1/messages": [message("older", 30), message("newest", 5), message("gone", 1, true)],
    });
    vi.mocked(api.post).mockResolvedValue({ data: { id: "c-1", workspace_id: "ws-1", kind: "thread", ticket_id: "t-1" } });
    renderPage();

    expect(await screen.findByText("updated 5m ago")).toBeInTheDocument();
  });

  it("puts links, pull requests and testing under Properties, above Plays", async () => {
    mockTicket({
      "/api/workspaces/ws-1/me": { role_name: "Member", permissions: ["plays:run"] },
      "/api/workspaces/ws-1/plays/applicable": [{ id: "play-1", label: "Fix with AI", type: "ticket", description: "", show_when_stage: "progress", can_run: true }],
    });
    renderPage();

    const headings = async () => (await screen.findAllByRole("heading", { level: 2 })).map((h) => h.textContent);
    await screen.findByRole("button", { name: /Fix with AI/ });
    const rail = await headings();
    const properties = rail.indexOf("Properties");
    expect(rail.slice(properties, properties + 5)).toEqual(["Properties", "Links", "Development", "Testing", "Plays"]);
  });

  it("holds the pipeline under the body, and marks the Ticket tab while its gate waits on the viewer", async () => {
    const run = {
      id: "pr-1", pipeline_id: "pl-1", name: "Plan and build", ticket_id: "t-1", person_id: "u-1", step: 0, state: "waiting", log: [], rev: 1, started_at: "", can_decide: true,
      steps: [{ kind: "gate", name: "Read the plan" }],
    };
    mockTicket({ "/api/plays/pipeline-runs": { run }, "/api/auth/me": { user: { id: "u-1", login: "alice", name: "Alice" } } });
    renderPage();

    const body = await screen.findByRole("tabpanel", { name: /Ticket/ });
    expect(await within(body).findByRole("heading", { name: "Pipeline" })).toBeInTheDocument();
    expect(within(body).getByText("Read the plan")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /Ticket.*a gate waits for your decision/ })).toBeInTheDocument();
  });
});

describe("TicketPage delete", () => {
  const canDelete = { "/api/workspaces/ws-1/me": { role_name: "Member", permissions: ["tickets:delete"] } };

  beforeEach(() => {
    vi.mocked(api.delete).mockReset().mockResolvedValue({ data: null });
  });

  it("is not offered to someone without tickets:delete", async () => {
    mockTicket({ "/api/workspaces/ws-1/me": { role_name: "Member", permissions: ["tickets:write"] } });
    renderPage();

    expect(await screen.findByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Actions for BE-7" })).not.toBeInTheDocument();
  });

  it("is locked with the reason for someone whose role shows locked actions, and deletes nothing", async () => {
    const user = userEvent.setup();
    mockTicket({ "/api/workspaces/ws-1/me": { role_name: "Member", permissions: ["tickets:write"], show_locked_actions: true } });
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Actions for BE-7" }));
    const remove = await screen.findByRole("button", { name: "Delete" });
    expect(remove).toHaveAttribute("aria-disabled", "true");
    await user.click(remove);
    expect(api.delete).not.toHaveBeenCalled();
  });

  it("names the ticket and what goes with it, and deletes nothing when cancelled", async () => {
    const user = userEvent.setup();
    mockTicket(canDelete);
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Actions for BE-7" }));
    await user.click(await screen.findByRole("button", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Delete BE-7?");
    expect(dialog).toHaveTextContent("Write migrations");
    expect(dialog).toHaveTextContent("labels, links, attachments and thread");
    expect(dialog).toHaveTextContent("can't be undone");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    expect(api.delete).not.toHaveBeenCalled();
    expect(screen.getByRole("heading", { name: "Write migrations" })).toBeInTheDocument();
  });

  it("deletes the ticket and returns to its project's board", async () => {
    const user = userEvent.setup();
    mockTicket(canDelete);
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Actions for BE-7" }));
    await user.click(await screen.findByRole("button", { name: "Delete" }));
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Delete ticket" }));

    expect(api.delete).toHaveBeenCalledWith("/api/tickets/t-1");
    expect(await screen.findByText("Board page")).toBeInTheDocument();
  });

  it("refuses to delete a ticket others were merged into, naming them, and sends nothing", async () => {
    const user = userEvent.setup();
    const merged = { id: "t-9", project_id: "p-1", prefix: "BE", number: 9, title: "Migrations fail", status: "st-done", done: true, finished: false };
    mockTicket({
      ...canDelete,
      "/api/tickets/t-1/ticket-links": { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [], blocks: [], blocked: false, parent: null, children: [], merged_from: [merged] },
    });
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Actions for BE-7" }));
    await user.click(await screen.findByRole("button", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("BE-7 can't be deleted");
    expect(dialog).toHaveTextContent("BE-9 was merged into it");
    expect(dialog).toHaveTextContent("Un-merge first");
    await user.click(within(dialog).getByRole("button", { name: "OK" }));

    expect(api.delete).not.toHaveBeenCalled();
  });

  it("keeps a ticket shown inside another page where it is", async () => {
    const user = userEvent.setup();
    mockTicket(canDelete);
    renderPage("/tickets/t-1", "t-1", true);

    await user.click(await screen.findByRole("button", { name: "Actions for BE-7" }));
    await user.click(await screen.findByRole("button", { name: "Delete" }));
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Delete ticket" }));

    await vi.waitFor(() => expect(toast.success).toHaveBeenCalledWith("Ticket deleted"));
    expect(api.delete).toHaveBeenCalledWith("/api/tickets/t-1");
    expect(screen.queryByText("Board page")).not.toBeInTheDocument();
  });
});

describe("TicketPage history", () => {
  const history = { versions: [{ version: 1, created_at: "2026-10-01T10:00:00Z", name: "", editor_ids: [], via: "", current: true }], changes: [] };

  it("opens the History dialog from the ticket's menu for a reader, who is not offered Delete", async () => {
    const user = userEvent.setup();
    mockTicket({ "/api/workspaces/ws-1/me": { role_name: "Member", permissions: ["tickets:read"] }, "/api/tickets/t-1/history": history, "/api/tickets/t-1/versions/1": { version: 1, body: "" } });
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Actions for BE-7" }));
    expect(screen.queryByRole("button", { name: "Delete" })).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "History" }));

    expect(await screen.findByRole("dialog", { name: "History" })).toBeInTheDocument();
  });
});

describe("TicketPage attachments", () => {
  // Writes tickets in p-1 and only reads in p-2; the sidebar's project is where the viewer happens to be looking.
  const me = {
    role_name: "Member",
    permissions: ["tickets:read"],
    show_locked_actions: true,
    projects: [
      { project_id: "p-1", actions: ["tickets:write"] },
      { project_id: "p-2", actions: [] },
    ],
  };

  it.each([
    { name: "the ticket's own project lets them write, though another is selected", selected: "p-2", ticketProject: "p-1", offered: true, inInbox: false },
    { name: "the selected project lets them write, but the ticket is in another", selected: "p-1", ticketProject: "p-2", offered: false, inInbox: false },
    { name: "a ticket opened from the Inbox follows its own project", selected: "p-2", ticketProject: "p-1", offered: true, inInbox: true },
  ])("$name", async ({ selected, ticketProject, offered, inInbox }) => {
    useWorkspaceStore.setState({ selectedProjectId: selected });
    mockTicket({ "/api/workspaces/ws-1/me": me, "/api/tickets/t-1": { ...ticketData, project_id: ticketProject } });
    renderPage("/tickets/t-1", inInbox ? "t-1" : undefined, inInbox);

    const add = await screen.findByRole("button", { name: "Add attachment" });
    if (offered) expect(add).not.toHaveAttribute("aria-disabled");
    if (!offered) expect(add).toHaveAttribute("aria-disabled", "true");
  });
});
