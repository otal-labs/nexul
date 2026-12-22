import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import {
  AccessPage,
  AutomationPage,
  AutomationsPage,
  ConfigurationPage,
  HomePage,
  InboxPage,
  MemoriesPage,
  RunnersPage,
  WorkspaceEntryPage,
  YourSettingsPage,
} from "@/pageChunks";
import { AppRouter } from "@/Router";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/hooks/useLiveEvents", () => ({ useLiveEvents: vi.fn() }));

// Records each load of the topology page's chunk, the heaviest one, which a stand-in keeps cheap to render.
const { pageLoads } = vi.hoisted(() => ({ pageLoads: [] as string[] }));
vi.mock("@/pages/TopologyPage", () => {
  pageLoads.push("TopologyPage");
  return { TopologyPage: () => <h1>Topology</h1> };
});

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return { ...actual, api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() } };
});

const user = {
  id: "u1",
  provider: "github",
  provider_user_id: "1",
  login: "onik97",
  name: "Onik",
  avatar_url: "",
  first_login_done: true,
  created_at: "",
};

const forbidden = Object.assign(new Error("forbidden"), { response: { status: 403, data: { message: "forbidden" } } });

const mockApi = (anywhere: string[], permissions: string[]) =>
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/auth/bootstrap-status") return { data: { configured: true } };
    if (url === "/api/auth/me") {
      return { data: { user, needs_owner_wizard: false, needs_first_login_wizard: false, instance_permissions: anywhere } };
    }
    if (url === "/api/workspaces") {
      return {
        data: [
          { id: "ws-1", name: "Acme", slug: "acme", created_at: "", updated_at: "" },
          { id: "ws-2", name: "Otal", slug: "otal", created_at: "", updated_at: "" },
        ],
      };
    }
    if (url === "/api/workspaces/ws-1/me" || url === "/api/workspaces/ws-2/me") return { data: { role_name: "Member", permissions } };
    if (url === "/api/me/welcome") return { data: { first_run_done: true, steps: [], dot: false } };
    if (url === "/api/team") throw forbidden;
    if (url === "/api/automations/a-1") throw forbidden;
    if (url === "/api/tickets/lanes") return { data: { items: [], total: 0, counts: { needs_you: 0, working: 0, in_review: 0, ready_to_merge: 0 } } };
    return { data: [] };
  });

const renderAt = (path: string) => {
  window.history.pushState({}, "", path);
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AppRouter />
    </QueryClientProvider>,
  );
};

// Loading each page a case opens once here keeps every case waiting on its render, not on a transform under full-suite load.
beforeAll(async () => {
  await Promise.all(
    [
      AccessPage,
      AutomationPage,
      AutomationsPage,
      ConfigurationPage,
      HomePage,
      InboxPage,
      MemoriesPage,
      RunnersPage,
      WorkspaceEntryPage,
      YourSettingsPage,
    ].map((page) => page.preload()),
  );
}, 60_000);

beforeEach(() => {
  localStorage.clear();
  vi.mocked(api.get).mockReset();
  useSessionStore.setState({ token: "t", isLoggedIn: true });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

// A module loads once per file, so both viewers are one test: the denied one must come before anything opens the page.
describe("gated page chunks", () => {
  it("loads a gated route's chunk only for a viewer who can open it, and shows anyone else not found", async () => {
    const loadedBefore = [...pageLoads];
    mockApi([], ["chat:read"]);
    const denied = renderAt("/acme/topology");
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
    expect(pageLoads).toEqual(loadedBefore);
    denied.unmount();

    mockApi([], ["topology:read"]);
    renderAt("/acme/topology");
    expect(await screen.findByRole("heading", { level: 1, name: "Topology" })).toBeInTheDocument();
    expect(pageLoads).toEqual(["TopologyPage"]);
  });
});

describe("route permissions", () => {
  it.each([
    { path: "/acme/runners", anywhere: [], permissions: [], page: "Runners" },
    { path: "/acme/topology", anywhere: [], permissions: ["chat:read"], page: null },
    { path: "/acme/automations", anywhere: [], permissions: ["chat:read"], page: null },
    { path: "/acme/board", anywhere: [], permissions: ["chat:read"], page: null },
    { path: "/acme/configuration", anywhere: [], permissions: ["chat:read"], page: null },
    { path: "/acme/configuration", anywhere: [], permissions: ["roles:write"], page: null },
    { path: "/acme/access", anywhere: [], permissions: ["roles:write"], page: "Access" },
    { path: "/acme/access", anywhere: [], permissions: ["chat:read"], page: null },
    { path: "/acme/configuration", anywhere: ["instance:read"], permissions: [], page: null },
    { path: "/acme/configuration", anywhere: ["members:write"], permissions: ["members:write"], page: null },
    { path: "/acme/access", anywhere: ["members:write"], permissions: ["members:write"], page: "Access" },
    { path: "/acme/access/roles/r-1", anywhere: [], permissions: ["roles:write"], page: "Access" },
    { path: "/settings", anywhere: ["connectors:read"], permissions: [], page: "Profile" },
    { path: "/acme/inbox", anywhere: [], permissions: [], page: "Inbox" },
  ])("$path with $permissions (anywhere: $anywhere) opens $page", async ({ path, anywhere, permissions, page }) => {
    mockApi(anywhere, permissions);
    renderAt(path);

    if (page === null) {
      expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
      return;
    }
    expect(await screen.findByRole("heading", { level: 1, name: page })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Page not found" })).not.toBeInTheDocument();
  });

  it("a deep link to an item the server refuses lands on not-found", async () => {
    mockApi([], ["automations:read"]);
    renderAt("/acme/automations/a-1");

    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
  });
});

describe("workspace URLs", () => {
  const everything = ["tickets:read", "docs:read", "memories:read", "topology:read", "roles:write"];

  it("opens the selected workspace's home from /", async () => {
    mockApi([], everything);
    renderAt("/");

    expect(await screen.findByRole("link", { name: "Open inbox" })).toHaveAttribute("href", "/acme/inbox");
    expect(window.location.pathname).toBe("/acme");
  });

  it.each(["/board", "/tickets/WEB-1", "/configuration/connectors", "/inbox", "/nope/board"])(
    "%s is not found: old unprefixed paths and unknown slugs have no page",
    async (path) => {
      mockApi(["connectors:read"], everything);
      renderAt(path);

      expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
    },
  );

  it("selects the workspace the URL names", async () => {
    mockApi([], everything);
    renderAt("/otal/inbox");

    expect(await screen.findByRole("heading", { level: 1, name: "Inbox" })).toBeInTheDocument();
    expect(useWorkspaceStore.getState()).toMatchObject({ selectedWorkspaceId: "ws-2", selectedWorkspaceSlug: "otal" });
  });

  it("a cold load into another workspace than the stored one sends no request for the stored one", async () => {
    mockApi([], everything);
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
    window.history.pushState({}, "", "/otal/inbox");
    await useWorkspaceStore.persist.rehydrate();
    renderAt("/otal/inbox");

    expect(await screen.findByRole("heading", { level: 1, name: "Inbox" })).toBeInTheDocument();
    const requests = () => vi.mocked(api.get).mock.calls.map((call) => JSON.stringify(call));
    await waitFor(() => expect(requests()).toContainEqual(JSON.stringify(["/api/chat/conversations", { params: { workspace_id: "ws-2", kind: "channel,voice_channel,dm,doc_thread" } }])));
    expect(requests().filter((request) => request.includes("ws-1"))).toEqual([]);
    expect(await screen.findByText("Nothing needs you.")).toBeInTheDocument();
  });
});

describe("tab URLs", () => {
  const readers = ["automations:read", "connectors:read"];
  it("/automations/hosts opens the list's Hosts tab, not an automation called hosts", async () => {
    mockApi([], readers);
    renderAt("/acme/automations/hosts");

    expect(await screen.findByRole("tab", { name: "Hosts", selected: true })).toBeInTheDocument();
    expect(api.get).not.toHaveBeenCalledWith("/api/automations/hosts");
  });

  it("/settings/connectors/github-app opens the GitHub App tab", async () => {
    mockApi(["connectors:read", "connectors:write"], []);
    renderAt("/settings/connectors/github-app");

    expect(await screen.findByRole("tab", { name: "GitHub App", selected: true })).toBeInTheDocument();
  });
});
