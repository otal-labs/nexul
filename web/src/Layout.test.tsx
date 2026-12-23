import { render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { Layout } from "@/Layout";
import { useFetchUnreadCount } from "@/hooks/NotificationHooks";
import { useLiveEvents } from "@/hooks/useLiveEvents";
import { useViewAsStore } from "@/stores/viewAsStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useSidebarStore } from "@/stores/sidebarStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/hooks/useLiveEvents", () => ({
  useLiveEvents: vi.fn(),
}));

vi.mock("@/hooks/NotificationHooks", () => ({
  useFetchInbox: () => ({ data: [] }),
  useFetchUnreadCount: vi.fn(() => ({ data: { count: 0 } })),
  useFetchUnreadByWorkspace: () => ({ data: {} }),
  useMarkNotificationsRead: () => ({ mutate: vi.fn(), isPending: false }),
  useMarkAllNotificationsRead: () => ({ mutate: vi.fn(), isPending: false }),
}));

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

// The server answers an Owner's `/me` with the whole grid; these are the actions the sidebar reads.
const ownerGrid = [
  "automations:read",
  "channels:delete",
  "channels:write",
  "chat:read",
  "chat:write",
  "docs:read",
  "docs:write",
  "members:write",
  "memories:read",
  "plays:read",
  "deploys:write",
  "projects:create",
  "projects:read",
  "projects:write",
  "roles:write",
  "stacks:write",
  "tickets:read",
  "topology:read",
];

// Sidebar entries are gated on the selected workspace's resolved `/me` permission list, so tests toggle this instead of a user field.
let meResponse = { role_name: "Owner", permissions: ownerGrid };
let projects: unknown[] = [];
let lanes = { items: [], total: 0, counts: { needs_you: 0, working: 0, in_review: 0, ready_to_merge: 0 } };
let machines: { id: string; name: string }[] = [];

const ownerUser = {
  id: "u1",
  provider: "github" as const,
  provider_user_id: "1",
  login: "oscar",
  name: "Oscar",
  avatar_url: "",
  first_login_done: true,
  created_at: "2026-08-12T12:00:00Z",
};
let authUser = ownerUser;

const renderLayout = (path = "/") => {
  const client = new QueryClient();
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route element={<Layout />}>
            <Route path="/" element={<div>page-content</div>} />
            <Route path="/wizard/onboarding/owner" element={<div>page-content</div>} />
            <Route path="/invite" element={<div>page-content</div>} />
            <Route path="/oauth/authorize" element={<div>page-content</div>} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

describe("Layout", () => {
  beforeEach(() => {
    localStorage.clear();
    useViewAsStore.getState().exit();
    useSessionStore.setState({ token: null, isLoggedIn: false });
    meResponse = { role_name: "Owner", permissions: ownerGrid };
    projects = [];
    machines = [{ id: "m-1", name: "box" }];
    lanes = { items: [], total: 0, counts: { needs_you: 0, working: 4, in_review: 0, ready_to_merge: 0 } };
    authUser = ownerUser;
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    useWorkspaceStore.persist.clearStorage();
    // The Workspace section starts folded; these tests read its links, so they open it as a person would once.
    useSidebarStore.setState({ workspaceNavOpen: true, collapsed: false });
    vi.mocked(api.get).mockReset();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      // The auth profile (AccountMenu/WorkspaceSwitcher read it via useFetchMe) must match exactly before the workspace-scoped /me, which this URL also ends with.
      if (url === "/api/auth/me") {
        return { data: { user: authUser, needs_owner_wizard: false, needs_first_login_wizard: false, instance_permissions: meResponse.permissions } };
      }
      if (url.endsWith("/me")) return { data: meResponse };
      if (url === "/api/projects") return { data: projects };
      if (url === "/api/tickets/lanes") return { data: lanes };
      if (url === "/api/machines") return { data: machines };
      if (url === "/api/me/welcome") return { data: { first_run_done: true, steps: [], dot: false } };
      if (url === "/api/team") throw new Error("403");
      if (url === "/api/workspaces") return { data: [{ id: "ws-1", name: "Acme", slug: "acme", created_at: "", updated_at: "" }] };
      return { data: [] };
    });
  });

  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("opens the live socket as the signed-in member, and leaves it closed while viewing as someone else", () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    const { unmount } = renderLayout();
    expect(useLiveEvents).toHaveBeenLastCalledWith(expect.any(Function));
    unmount();

    useViewAsStore.getState().start({ workspaceId: "ws-1", workspaceName: "Acme", userId: "u-alice", name: "Alice", avatarUrl: "" });
    renderLayout();
    expect(useLiveEvents).toHaveBeenLastCalledWith(null);
    expect(screen.getByText(/This view is read only/)).toBeInTheDocument();
  });

  it("gives guests the page alone, with no sidebar", () => {
    renderLayout();
    expect(screen.getByText("page-content")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Nexul" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /collapse sidebar|expand sidebar/i })).not.toBeInTheDocument();
  });

  it("draws a signed-in invitation in its own full-screen frame, not inside the app frame a wizard gets", () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    const { container, unmount } = renderLayout("/invite");
    expect(container.querySelector(".app-frame")).toBeNull();
    unmount();
    const consent = renderLayout("/oauth/authorize");
    expect(consent.container.querySelector(".app-frame")).toBeNull();
    consent.unmount();
    expect(renderLayout("/wizard/onboarding/owner").container.querySelector(".app-frame")).not.toBeNull();
  });

  it("shows the signed-in nav and account menu trigger", async () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    renderLayout();
    expect(await screen.findByRole("link", { name: /^Topology/ })).toBeInTheDocument();
    expect(await screen.findByText("Oscar")).toBeInTheDocument();
  });

  it("shows the Inbox link for signed-in users", () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    renderLayout();
    expect(screen.getByRole("link", { name: "Inbox" })).toHaveAttribute("href", "/acme/inbox");
  });

  it("shows the unread count badge on the Inbox link", () => {
    vi.mocked(useFetchUnreadCount).mockReturnValueOnce({ data: { count: 3 } } as ReturnType<
      typeof useFetchUnreadCount
    >);
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    renderLayout();
    expect(screen.getByRole("link", { name: /Inbox/ })).toHaveTextContent("3");
  });

  it("names the Inbox count on the rail, where only a dot shows", () => {
    vi.mocked(useFetchUnreadCount).mockReturnValueOnce({ data: { count: 3 } } as ReturnType<
      typeof useFetchUnreadCount
    >);
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    useSidebarStore.setState({ collapsed: true });
    renderLayout();
    expect(screen.getByRole("link", { name: "Inbox, 3 unread" })).not.toHaveTextContent("3");
  });

  it("counts what needs the viewer in the selected workspace beside the unread count, in the inbox's own request, and hides it at zero", async () => {
    lanes = { ...lanes, counts: { ...lanes.counts, needs_you: 2 } };
    vi.mocked(useFetchUnreadCount).mockReturnValue({ data: { count: 3 } } as ReturnType<typeof useFetchUnreadCount>);
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    const { unmount } = renderLayout();
    expect(await screen.findByRole("link", { name: "Inbox, 2 need you, 3 unread" })).toHaveTextContent("Inbox23");
    const asked = vi.mocked(api.get).mock.calls.filter(([url]) => url === "/api/tickets/lanes");
    expect(asked).toEqual([["/api/tickets/lanes", { params: { workspace_id: "ws-1", lane: "needs_you", limit: 5 } }]]);
    unmount();

    lanes = { ...lanes, counts: { ...lanes.counts, needs_you: 0 } };
    renderLayout();
    await screen.findByText("Oscar");
    expect(screen.getByRole("link", { name: "Inbox, 3 unread" })).toHaveTextContent("Inbox3");
    vi.mocked(useFetchUnreadCount).mockReturnValue({ data: { count: 0 } } as ReturnType<typeof useFetchUnreadCount>);
  });

  it("reaches Configuration from the Workspace section and Your settings from the footer gear, with no Members or Settings links", async () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    renderLayout();
    await screen.findByText("Oscar");
    expect(await screen.findByRole("link", { name: "Configuration" })).toHaveAttribute("href", "/acme/configuration");
    expect(screen.getByRole("link", { name: "Your settings" })).toHaveAttribute("href", "/settings");
    expect(screen.queryByRole("link", { name: "Members" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Settings" })).not.toBeInTheDocument();
  });

  it("selects the first workspace when nothing is selected, even on an onboarding route with no switcher", async () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    useWorkspaceStore.setState({ selectedWorkspaceId: "" });
    renderLayout("/wizard/onboarding/owner");
    await vi.waitFor(() => expect(useWorkspaceStore.getState().selectedWorkspaceId).toBe("ws-1"));
  });

  it("falls back to the first workspace when the persisted selection is no longer a membership", async () => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-revoked" });
    renderLayout();
    await vi.waitFor(() => expect(useWorkspaceStore.getState().selectedWorkspaceId).toBe("ws-1"));
  });

  it.each(["/wizard/onboarding/owner", "/invite"])("hides the sidebar on %s so the page owns the viewport", (path) => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    renderLayout(path);
    expect(screen.getByText("page-content")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Nexul" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /collapse sidebar|expand sidebar/i })).not.toBeInTheDocument();
  });

  const hrefs = (region: HTMLElement | null) =>
    region ? within(region).queryAllByRole("link").map((link) => link.getAttribute("href")) : [];
  const workspaceTargets = () => hrefs(screen.queryByRole("group", { name: "Workspace" }));
  const mainTargets = () => hrefs(screen.queryByRole("navigation", { name: "Main" })).filter((href) => !workspaceTargets().includes(href));
  const createButtons = () =>
    ["New channel", "New voice channel", "New direct message"].filter((name) => screen.queryByRole("button", { name }));
  const member = ownerUser;

  it.each([
    {
      name: "the Owner sees every entry and every create action",
      user: ownerUser,
      permissions: ownerGrid,
      main: ["/acme/inbox", "/acme/board/BE", "/acme/releases", "/acme/projects/BE/interview", "/acme/docs", "/acme/memories", "/acme/projects/BE/settings"],
      workspace: ["/acme/calendar", "/acme/runners", "/acme/topology", "/acme/agent", "/acme/automations", "/acme/access", "/acme/configuration"],
      create: ["New channel", "New voice channel", "New direct message"],
    },
    {
      name: "a member who reads chat and tickets sees the board, the releases and only Runners of the workspace",
      user: member,
      permissions: ["chat:read", "tickets:read"],
      main: ["/acme/inbox", "/acme/board/BE", "/acme/releases"],
      workspace: ["/acme/calendar", "/acme/runners", "/acme/agent"],
      create: [],
    },
    {
      name: "a member who reads docs sees the one Docs entry and no Memories",
      user: member,
      permissions: ["docs:read"],
      main: ["/acme/inbox", "/acme/docs"],
      workspace: ["/acme/calendar", "/acme/runners", "/acme/agent"],
      create: [],
    },
    {
      name: "a member who reads topology sees Runners beside it",
      user: member,
      permissions: ["topology:read"],
      main: ["/acme/inbox"],
      workspace: ["/acme/calendar", "/acme/runners", "/acme/topology", "/acme/agent"],
      create: [],
    },
    {
      name: "a member who manages roles reaches Access alone",
      user: member,
      permissions: ["roles:write"],
      main: ["/acme/inbox"],
      workspace: ["/acme/calendar", "/acme/runners", "/acme/agent", "/acme/access"],
      create: [],
    },
    {
      name: "a member who may only chat starts direct messages but not channels",
      user: member,
      permissions: ["chat:write"],
      main: ["/acme/inbox"],
      workspace: ["/acme/calendar", "/acme/runners", "/acme/agent"],
      create: ["New direct message"],
    },
  ])("sidebar by permission: $name", async ({ user, permissions, main, workspace, create }) => {
    useSessionStore.setState({ token: "t", isLoggedIn: true });
    authUser = user;
    meResponse = { role_name: "Member", permissions };
    projects = [{ id: "p-1", name: "Backend", prefix: "BE", position: 0, setup: { finished: true, steps: {} }, created_at: "", updated_at: "" }];
    renderLayout();

    await waitFor(() => {
      expect(mainTargets()).toEqual(main);
      expect(workspaceTargets()).toEqual(workspace);
      expect(createButtons()).toEqual(create);
    });
    expect(screen.queryByRole("button", { name: "Workspace" }) !== null).toBe(workspace.length > 0);
  });
});
