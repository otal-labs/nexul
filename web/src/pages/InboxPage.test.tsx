import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { InboxPage } from "@/pages/InboxPage";
import { TicketPage } from "@/pageChunks";
import { useInboxFilterStore } from "@/stores/inboxFilterStore";
import { useInboxFolderStore } from "@/stores/inboxFolderStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/components/doc/collab/useCollabSession", () => ({
  useCollabSession: () => null,
}));

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

// The detail pane loads these lazily; compiling them cold inside a test's wait outlasts it on a busy machine.
await Promise.all([TicketPage.preload(), import("@/pages/DocPage"), import("@/pages/MemoryPage")]);

const ticketNotification = {
  id: "n1",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "ticket.assigned",
  subject_type: "ticket",
  subject_id: "t-1",
  subject_title: "Write migrations",
  read: false,
  created_at: "2026-08-12T12:00:00Z",
};

const docNotification = {
  id: "n2",
  user_id: "u1",
  workspace_id: "ws-1",
  kind: "doc.updated",
  subject_type: "doc",
  subject_id: "doc-1",
  subject_title: "Spec",
  read: true,
  created_at: "2026-08-12T11:00:00Z",
};

const ticketData = {
  id: "t-1",
  project_id: "p-1",
  category_id: "",
  type_id: "ticket-type-task",
  title: "Write migrations",
  body: "Add the runner.",
  status: "in_progress",
  number: 7,
  doc_id: "",
  developer: "",
  tester: "",
  reporter: { kind: "user", login: "onik97" },
  labels: [],
  created_at: "2026-08-02T12:00:00Z",
  updated_at: "2026-08-02T12:00:00Z",
};

const docData = {
  id: "doc-1",
  project_id: "p-1",
  title: "Spec",
  body: "The plan.",
  version: 1,
  archived: false,
  created_at: "2026-08-02T12:00:00Z",
  updated_at: "2026-08-02T12:00:00Z",
};

const renderPage = (path = "/acme/inbox") =>
  renderWithClient(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/acme/inbox/:rowKey?/:tab?" element={<InboxPage />} />
      </Routes>
    </MemoryRouter>,
  );

const mockApiResponse = (url: string) => {
    if (url === "/api/notifications") return Promise.resolve({ data: [ticketNotification, docNotification] });
    if (url === "/api/tickets/t-1") return Promise.resolve({ data: ticketData });
    if (url === "/api/tickets/t-1/ticket-links") return Promise.resolve({ data: { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [], blocks: [], blocked: false, parent: null, children: [] } });
    if (url === "/api/docs/doc-1") return Promise.resolve({ data: docData });
    if (url === "/api/pairing/presence") return Promise.resolve({ data: { computers: {} } });
    if (url === "/api/permissions/explain") return Promise.resolve({ data: { effective: [] } });
    if (url.endsWith("/watchers")) return Promise.resolve({ data: { watchers: [], watching: false } });
    if (url.endsWith("/clarification")) return Promise.resolve({ data: { rounds: [], running: false, closed: false, can_answer: true, can_close: false } });
    if (url.endsWith("/notes")) return Promise.resolve({ data: { conversation_id: "", notes: [] } });
    if (/\/(evidence|visual)$/.test(url)) return Promise.resolve({ data: null });
    return Promise.resolve({ data: [] });
};

const mockApi = () => vi.mocked(api.get).mockImplementation(mockApiResponse);

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceSlug: "acme" });
  useInboxFolderStore.setState({ collapsed: [] });
  useInboxFilterStore.setState({ filter: "all" });
});

describe("InboxPage", () => {
  it("opens the row its path names", async () => {
    mockApi();
    renderPage("/acme/inbox/doc:doc-1");
    expect(await screen.findByRole("heading", { name: "Spec" })).toBeInTheDocument();
    const list = screen.getByRole("navigation", { name: "Notifications" });
    expect(within(list).getByRole("button", { name: /Spec/ })).toHaveAttribute("aria-current", "true");
  });

  it("opens a row into the path and leads back to the list from the Inbox crumb", async () => {
    mockApi();
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const user = userEvent.setup();
    renderPage();

    await user.click(await within(screen.getByRole("navigation", { name: "Notifications" })).findByRole("button", { name: /Write migrations/ }));
    expect(await screen.findByRole("heading", { name: "Write migrations" })).toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Inbox" }));
    await waitFor(() => expect(screen.queryByRole("heading", { name: "Write migrations" })).not.toBeInTheDocument());
    expect(screen.getByRole("navigation", { name: "Notifications" })).toBeInTheDocument();
  });

  it("says a deleted ticket is gone, without its id, and leads back to the list", async () => {
    vi.mocked(api.get).mockImplementation((url: string) =>
      url === "/api/tickets/t-1" ? Promise.reject(Object.assign(new Error("get ticket t-1: not found"), { response: { status: 404 } })) : mockApiResponse(url),
    );
    renderPage("/acme/inbox/ticket:t-1");
    expect(await screen.findByRole("heading", { name: "This isn't here any more" })).toBeInTheDocument();
    expect(screen.queryByText(/not found/)).not.toBeInTheDocument();
    expect(within(screen.getByRole("navigation", { name: "breadcrumb" })).getByRole("link", { name: "Inbox" })).toHaveAttribute("href", expect.stringMatching(/\/inbox$/));
  });

  it("opens the move notice on what to do, with the way to Computers", async () => {
    const moveNotice = { ...ticketNotification, id: "n3", kind: "computer.move_requested", subject_type: "computer", subject_id: "c-laptop", subject_title: "Move your computers to the Nexul app" };
    vi.mocked(api.get).mockImplementation((url: string) => (url === "/api/notifications" ? Promise.resolve({ data: [moveNotice] }) : mockApiResponse(url)));
    renderPage("/acme/inbox/n:n3");

    const list = await screen.findByRole("navigation", { name: "Notifications" });
    expect(await within(list).findByRole("button", { name: /Move your computers to the Nexul app.*move to the Nexul app/ })).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Move your computers to the Nexul app" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open Computers" })).toHaveAttribute("href", expect.stringContaining("?computers="));
  });

  it.each([
    ["runner:box-1", "The runner box-1's 1Password token was rejected. Set a new one with `nexul runner 1password box-1`.", "Open runners", "/acme/runners"],
    ["server:", "The server's 1Password token was rejected. Set a new one with `nexul server 1password`.", "Open connectors", "/settings/connectors"],
  ])("opens a rejected token notice (%s) on its command, with the way to the page that shows it", async (subjectId, title, link, href) => {
    const notice = { ...ticketNotification, id: "n6", kind: "secret_manager.token_rejected", subject_type: "secrets_manager", subject_id: subjectId, subject_title: title };
    vi.mocked(api.get).mockImplementation((url: string) => (url === "/api/notifications" ? Promise.resolve({ data: [notice] }) : mockApiResponse(url)));
    renderPage("/acme/inbox/n:n6");

    expect(await screen.findByRole("heading", { name: title })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: link })).toHaveAttribute("href", href);
  });

  it("opens an interview notice on the way to the project's Interview, never as a ticket", async () => {
    const notice = { ...ticketNotification, id: "n5", kind: "play.run_waiting", subject_type: "interview", subject_id: "p-1", subject_title: "Interview needs your answer on Backend" };
    vi.mocked(api.get).mockImplementation((url: string) => (url === "/api/notifications" ? Promise.resolve({ data: [notice] }) : mockApiResponse(url)));
    renderPage("/acme/inbox/n:n5");

    expect(await screen.findByRole("heading", { name: "Interview needs your answer on Backend" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open interview" })).toHaveAttribute("href", "/acme/projects/p-1/interview");
    expect(vi.mocked(api.get).mock.calls.some(([url]) => String(url).startsWith("/api/tickets/"))).toBe(false);
  });

  it("opens a meeting notice on the calendar, with the meeting's panel", async () => {
    const notice = { ...ticketNotification, id: "n4", kind: "meeting.invited", subject_type: "meeting", subject_id: "m-1", subject_title: "Standup" };
    vi.mocked(api.get).mockImplementation((url: string) => (url === "/api/notifications" ? Promise.resolve({ data: [notice] }) : mockApiResponse(url)));
    const Calendar = () => <output aria-label="calendar">{useLocation().pathname + useLocation().search}</output>;
    renderWithClient(
      <MemoryRouter initialEntries={["/acme/inbox/n:n4"]}>
        <Routes>
          <Route path="/acme/inbox/:rowKey?/:tab?" element={<InboxPage />} />
          <Route path="/acme/calendar" element={<Calendar />} />
        </Routes>
      </MemoryRouter>,
    );
    expect(await screen.findByLabelText("calendar")).toHaveTextContent("/acme/calendar?meeting=m-1");
  });

  it("falls back to the list when the path names a row that is gone", async () => {
    mockApi();
    renderPage("/acme/inbox/n:gone");
    const list = await screen.findByRole("navigation", { name: "Notifications" });
    expect(await within(list).findByRole("button", { name: /Write migrations/ })).toHaveAttribute("aria-current", "false");
    expect(screen.queryByRole("heading", { name: "Write migrations" })).not.toBeInTheDocument();
  });

  it("shows when it happened on every row, tickets as well as docs", async () => {
    mockApi();
    renderPage();
    const list = await screen.findByRole("navigation", { name: "Notifications" });
    expect(await within(list).findByRole("button", { name: /Write migrations.*(Aug 12|12 Aug).*assigned to you/ })).toBeInTheDocument();
    expect(within(list).getByRole("button", { name: /Spec.*(Aug 12|12 Aug)/ })).toBeInTheDocument();
  });

  it("keeps the list in its pane beside a placeholder until a row is picked", async () => {
    mockApi();
    renderPage();
    expect(await screen.findByText("Select a notification")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: /^Inbox/ })).toHaveTextContent("Inbox1");
  });

  it("lists only what is unread under Unread", async () => {
    mockApi();
    const user = userEvent.setup();
    renderPage();
    const list = await screen.findByRole("navigation", { name: "Notifications" });
    await within(list).findByRole("button", { name: /Spec/ });
    await user.click(screen.getByRole("radio", { name: "Unread" }));
    expect(within(list).queryByRole("button", { name: /Spec/ })).not.toBeInTheDocument();
    expect(within(list).getByRole("button", { name: /Write migrations/ })).toBeInTheDocument();
  });

  it("keeps the open row under Unread once it is read", async () => {
    mockApi();
    useInboxFilterStore.setState({ filter: "unread" });
    renderPage("/acme/inbox/doc:doc-1");
    const list = await screen.findByRole("navigation", { name: "Notifications" });
    expect(await within(list).findByRole("button", { name: /Spec/ })).toHaveAttribute("aria-current", "true");
  });

  it("says nothing is unread under Unread when everything is read", async () => {
    vi.mocked(api.get).mockImplementation((url: string) => (url === "/api/notifications" ? Promise.resolve({ data: [docNotification] }) : mockApiResponse(url)));
    useInboxFilterStore.setState({ filter: "unread" });
    renderPage();
    expect(await screen.findByText("Nothing unread")).toBeInTheDocument();
  });

  it("opens an already read notification without marking it read again", async () => {
    mockApi();
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const user = userEvent.setup();
    renderPage();

    await screen.findByText("Spec");
    await user.click(within(screen.getByRole("navigation", { name: "Notifications" })).getByText("Spec"));

    expect(await screen.findByRole("heading", { name: "Spec" })).toBeInTheDocument();
    expect(api.post).not.toHaveBeenCalled();
  });

  it("marks read when selecting an unread notification", async () => {
    mockApi();
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const user = userEvent.setup();
    renderPage();

    const list = screen.getByRole("navigation", { name: "Notifications" });
    await user.click(await within(list).findByRole("button", { name: /Write migrations/ }));
    expect(api.post).toHaveBeenCalledWith("/api/notifications/n1/read");
  });

  it("opens a doc grouped under its folder and marks every unread notification about it read", async () => {
    const inGetSource = { subject_type: "doc", subject_id: "doc-ep07", subject_title: "GetSource EP07: Bluesky feeds", folder_id: "f-gs", folder_name: "GetSource", folder_is_default: false };
    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === "/api/notifications")
        return Promise.resolve({
          data: [
            ticketNotification,
            { ...docNotification, ...inGetSource, id: "u2", kind: "doc.updated", read: false, created_at: "2026-08-12T10:00:00Z" },
            { ...docNotification, ...inGetSource, id: "u1", kind: "doc.updated", read: true, created_at: "2026-08-12T09:00:00Z" },
            { ...docNotification, ...inGetSource, id: "c1", kind: "doc.created", read: false, created_at: "2026-08-12T08:00:00Z" },
          ],
        });
      if (url === "/api/docs/doc-ep07") return Promise.resolve({ data: { ...docData, id: "doc-ep07", title: "GetSource EP07: Bluesky feeds" } });
      return mockApiResponse(url);
    });
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const user = userEvent.setup();
    renderPage();

    const folder = await screen.findByRole("region", { name: "GetSource" });
    expect(within(folder).getByRole("button", { name: /GetSource/ })).toHaveTextContent(/GetSource\s*1$/);
    await user.click(within(folder).getByRole("button", { name: /EP07: Bluesky feeds/ }));

    expect(await screen.findByRole("heading", { name: "GetSource EP07: Bluesky feeds" })).toBeInTheDocument();
    expect(vi.mocked(api.post).mock.calls.map(([url]) => url).sort()).toEqual([
      "/api/notifications/c1/read",
      "/api/notifications/u2/read",
    ]);
  });

  it("hides a folder's docs when it is collapsed", async () => {
    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === "/api/notifications")
        return Promise.resolve({ data: [ticketNotification, { ...docNotification, subject_title: "GetSource EP01", folder_id: "f-gs", folder_name: "GetSource", folder_is_default: false }] });
      return mockApiResponse(url);
    });
    const user = userEvent.setup();
    renderPage();

    const folder = await screen.findByRole("region", { name: "GetSource" });
    expect(within(folder).getByText("EP01")).toBeInTheDocument();
    await user.click(within(folder).getByRole("button", { expanded: true }));
    expect(within(folder).queryByText("EP01")).not.toBeInTheDocument();
  });

  it("puts a read notification back to unread from its menu", async () => {
    mockApi();
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const user = userEvent.setup();
    renderPage();

    const list = await screen.findByRole("navigation", { name: "Notifications" });
    await user.pointer({ keys: "[MouseRight]", target: await within(list).findByText("Spec") });
    await user.click(await screen.findByRole("menuitem", { name: "Mark unread" }));
    expect(api.post).toHaveBeenCalledWith("/api/notifications/n2/unread");
  });

  it("marks all notifications read and moves focus to the first row as the button leaves", async () => {
    mockApi();
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const user = userEvent.setup();
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Mark all read" }));
    expect(api.post).toHaveBeenCalledWith("/api/notifications/read-all", undefined, expect.anything());
    expect(within(screen.getByRole("navigation", { name: "Notifications" })).getAllByRole("button")[0]).toHaveFocus();
  });

  it("shows the empty state when there are no notifications", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [] });
    renderPage();
    expect(await screen.findByText("No notifications")).toBeInTheDocument();
    expect(screen.getByText("Assignments, mentions and changes to what you follow land here.")).toBeInTheDocument();
  });
});
