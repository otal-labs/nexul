import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor, within } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { StackScreen } from "@/components/deploys/StackScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const mockPush = jest.fn();
const mockAccess: { current: boolean } = { current: true };
jest.mock("@/hooks/WorkspaceHooks", () => ({
  ...jest.requireActual<object>("@/hooks/WorkspaceHooks"),
  useAreaAccess: () => () => mockAccess.current,
}));

jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: mockPush }),
  useLocalSearchParams: () => ({ id: "s-1" }),
}));

const baseStack = { id: "s-1", project_id: "p-1", name: "api", machine: "hetzner-1", strategy: "run", managed: true };
let stack: typeof baseStack & { slug?: string; secrets_changed?: string[]; runbooks?: { doc_id: string; title: string; snippet: string }[]; outages?: unknown[]; degraded?: unknown[] };

const web = { id: "c-1", stack_id: "s-1", name: "web", declared: { image: "nginx" }, status: "running" };

let me: MyWorkspaceInfo;
let explained: { action: string; allowed: boolean; source: { kind: string; sentence: string } }[];
let errors: unknown;
let checks: { id: string; name: string; enabled: boolean; failing_since?: string }[];
let client: QueryClient;

const renderScreen = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <StackScreen />
    </QueryClientProvider>,
  );
};

const renderWithLatest = (status: string, services: unknown[] = []) => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url === "/api/workspaces/ws-1/me") return Promise.resolve(me);
    if (url === "/api/stacks/s-1") return Promise.resolve(stack);
    if (url === "/api/stacks/s-1/services") return Promise.resolve(services);
    if (url.startsWith("/api/permissions/explain")) return Promise.resolve({ effective: explained });
    if (url.startsWith("/api/stacks/s-1/errors")) return Promise.resolve(errors);
    if (url === "/api/stacks/s-1/checks") return Promise.resolve({ checks, hostnames: [] });
    if (url === "/api/stacks/s-1/ownership") return Promise.resolve({ stack_id: "s-1", owner: "", rules: [], codeowners: false });
    if (url.startsWith("/api/stacks/s-1/stats")) return Promise.resolve({ from: "2026-09-29T09:00:00Z", step_seconds: 60, services: [], deploys: [], host_memory: 0 });
    const items = [
      { id: "d-2", stack_id: "s-1", image: "api:2", status, created_at: "2026-09-29T10:00:00Z" },
      { id: "d-1", stack_id: "s-1", image: "api:1", status: "healthy", created_at: "2026-09-28T10:00:00Z" },
    ];
    return Promise.resolve({ items, total: items.length, last_healthy: items[1] });
  });
  return renderScreen();
};

beforeEach(() => {
  stack = baseStack;
  explained = [];
  checks = [];
  errors = { stack_id: "s-1", groups: [], total: 0 };
  mockPush.mockReset();
  mockAccess.current = true;
  me = { role_name: "Developer", permissions: ["deploys:write"], show_locked_actions: false };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("StackScreen", () => {
  test("the last deploy reads in deploy words, never as the stack's health", async () => {
    await renderWithLatest("healthy", [web]);

    const well = within((await screen.findByText("Last deploy")).parent!);
    expect(well.getByText("Succeeded")).toBeTruthy();
    expect(well.queryByText(/healthy/i)).toBeNull();
  });

  test("a service row opens that service's logs for a viewer who can read them", async () => {
    await renderWithLatest("healthy", [web]);

    await userEvent.press(await screen.findByRole("button", { name: "Logs for web" }));

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/deploys/stack/[id]/logs/[service]", params: { id: "s-1", service: "web" } });
  });

  test("a down service reads down and opens its episode", async () => {
    stack = { ...baseStack, outages: [{ id: "out-1", service: "web", container: "api-web-1", started_at: "2026-09-29T10:42:00Z", exit_code: 137, oom: true, restart_count: 0 }] };
    await renderWithLatest("healthy", [web]);

    await userEvent.press(await screen.findByText(/^Down since \d\d:\d\d · exit 137 · out of memory$/));

    expect(screen.getByText("down")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith({ pathname: "/deploys/stack/[id]/episodes/[episodeId]", params: { id: "s-1", episodeId: "out-1" } });
  });

  test("a service that runs unhealthy says so and opens its episode", async () => {
    stack = { ...baseStack, degraded: [{ id: "h-1", service: "web", container: "api-web-1", started_at: "2026-09-29T10:42:00Z", output: "connection refused" }] };
    await renderWithLatest("healthy", [web]);

    await userEvent.press(await screen.findByText(/^Unhealthy since \d\d:\d\d · connection refused$/));

    expect(screen.getByText("unhealthy")).toBeTruthy();
    expect(mockPush).toHaveBeenCalledWith({ pathname: "/deploys/stack/[id]/episodes/[episodeId]", params: { id: "s-1", episodeId: "h-1" } });
  });

  test("a service its first deploy left failing takes the place of the row guessed before anything ran", async () => {
    stack = { ...baseStack, slug: "api", strategy: "compose", degraded: [{ id: "h-1", service: "worker", container: "api-worker-1", started_at: "2026-09-29T10:42:00Z" }] };
    await renderWithLatest("failed", [{ id: "c-1", stack_id: "s-1", name: "api", declared: {}, status: "pending" }]);

    expect(await screen.findByText("worker")).toBeTruthy();
    expect(screen.getByText("unhealthy")).toBeTruthy();
    expect(screen.queryByText("pending")).toBeNull();
    expect(screen.queryByRole("button", { name: "Logs for worker" })).toBeNull();
  });

  test("a service row is plain, with no logs affordance, without the permission", async () => {
    mockAccess.current = false;
    await renderWithLatest("healthy", [web]);

    expect(await screen.findByText("web")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Logs for web" })).toBeNull();
  });

  test("Redeploy follows the stack's own answer over the role's", async () => {
    me = { role_name: "DevOps", permissions: ["deploys:write"], show_locked_actions: true };
    explained = [{ action: "deploys:write", allowed: false, source: { kind: "no_deploy_to", sentence: "No Deploy to on machine edge-box" } }];
    await renderWithLatest("healthy", [web]);

    // Re-queried: the live button shows first and the locked one replaces it when the stack's answer arrives.
    await waitFor(() => expect(screen.getByRole("button", { name: "Redeploy" }).props.accessibilityHint).toBe("No Deploy to on machine edge-box"));
  });

  test.each(["pending", "running"])("Redeploy is held back while the latest deploy is %s", async (status) => {
    await renderWithLatest(status);

    const button = await screen.findByRole("button", { name: "Deploy in progress" });
    expect(button).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Redeploy" })).toBeNull();
  });

  test("Redeploy is offered once the latest deploy has finished", async () => {
    await renderWithLatest("failed");

    expect(await screen.findByRole("button", { name: "Redeploy" })).toBeEnabled();
  });

  test("Redeploy is left out for a viewer whose roles can't deploy", async () => {
    me = { role_name: "Client", permissions: ["stacks:read"], show_locked_actions: false };
    await renderWithLatest("failed");

    expect(await screen.findByText("Deploy history")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Redeploy" })).toBeNull();
  });

  test("Redeploy is locked and starts nothing for a viewer whose role shows locked actions", async () => {
    me = { role_name: "Junior Developer", permissions: ["stacks:read"], show_locked_actions: true };
    await renderWithLatest("failed");

    await userEvent.press(await screen.findByRole("button", { name: "Redeploy" }));

    expect(mockPush).not.toHaveBeenCalled();
  });
});

describe("StackScreen health", () => {
  const since = "2026-09-29T10:00:00Z";

  test("names the one enabled check in an open episode, and clears when its recovery frame arrives", async () => {
    checks = [
      { id: "k-1", name: "Uptime", enabled: true, failing_since: since },
      { id: "k-2", name: "Nightly job", enabled: false, failing_since: since },
      { id: "k-3", name: "Status page", enabled: true },
    ];
    await renderWithLatest("healthy", [web]);

    expect(await screen.findByText("Uptime failing")).toBeTruthy();
    expect(screen.queryByText(/Nightly job/)).toBeNull();

    checks = checks.map((c) => ({ id: c.id, name: c.name, enabled: c.enabled }));
    await act(async () => dispatch(client)({ topic: "stack.check_recovered", type: "event", payload: { stack_id: "s-1" } }));

    await waitFor(() => expect(screen.queryByText("Health")).toBeNull());
    expect(screen.getByText("Last deploy")).toBeTruthy();
  });

  test("several failing checks read as a count over their names", async () => {
    checks = [
      { id: "k-1", name: "Uptime", enabled: true, failing_since: since },
      { id: "k-2", name: "Nightly job", enabled: true, failing_since: since },
    ];
    await renderWithLatest("healthy", [web]);

    expect(await screen.findByText("2 checks failing")).toBeTruthy();
    expect(screen.getByText("Uptime, Nightly job")).toBeTruthy();
  });
});

describe("StackScreen runbooks", () => {
  const restart = { doc_id: "doc-1", title: "Restart acme-web safely", snippet: "Drain the load balancer first." };
  const stackReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url === "/api/stacks/s-1").length;

  test("a stack with none shows no Runbooks section", async () => {
    await renderWithLatest("healthy", [web]);

    expect(await screen.findByText("Deploy history")).toBeTruthy();
    expect(screen.queryByText("Runbooks")).toBeNull();
  });

  test("a runbook opens its doc", async () => {
    stack = { ...baseStack, runbooks: [restart] };
    await renderWithLatest("healthy", [web]);

    await userEvent.press(await screen.findByRole("button", { name: "Runbook Restart acme-web safely" }));

    expect(mockPush).toHaveBeenCalledWith("/more/docs/doc-1");
  });

  test("a runbooks frame rereads only the stack it names", async () => {
    await renderWithLatest("healthy", [web]);
    await screen.findByText("Deploy history");
    const before = stackReads();

    stack = { ...baseStack, runbooks: [restart] };
    await act(async () => dispatch(client)({ topic: "stack.runbooks_changed", type: "event", payload: { project_id: "p-1", stack_id: "s-2" } }));
    expect(stackReads()).toBe(before);

    await act(async () => dispatch(client)({ topic: "stack.runbooks_changed", type: "event", payload: { project_id: "p-1", stack_id: "s-1" } }));
    expect(await screen.findByText("Restart acme-web safely")).toBeTruthy();
  });

  test("a folder that moves under other rules rereads the stack, a renamed one doesn't", async () => {
    stack = { ...baseStack, runbooks: [restart] };
    await renderWithLatest("healthy", [web]);
    await screen.findByText("Restart acme-web safely");
    const before = stackReads();
    stack = { ...baseStack, runbooks: [] };
    const moved = (from: string) => ({ topic: "doc.folder.updated", type: "event", payload: { folder: { id: "f-1", project_id: "p-1", parent_id: "f-2" }, previous_parent_id: from } });

    await act(async () => dispatch(client)(moved("f-2")));
    expect(stackReads()).toBe(before);

    await act(async () => dispatch(client)(moved("")));
    await waitFor(() => expect(screen.queryByText("Restart acme-web safely")).toBeNull());
  });
});

describe("StackScreen errors", () => {
  test("a viewer without stacks:logs gets no Errors section and never reads them", async () => {
    mockAccess.current = false;
    jest.mocked(api.get).mockClear();
    await renderWithLatest("healthy", [web]);

    expect(await screen.findByText("Deploy history")).toBeTruthy();
    expect(screen.queryByText("Errors")).toBeNull();
    expect(jest.mocked(api.get).mock.calls.some(([url]) => url.startsWith("/api/stacks/s-1/errors"))).toBe(false);
  });

  test("a viewer with stacks:logs sees the stack's errors", async () => {
    await renderWithLatest("healthy", [web]);

    expect(await screen.findByText("Error tracking is off. Turn it on from the web.")).toBeTruthy();
  });
});

describe("StackScreen deploy history", () => {
  test("loads the newest 25 and the next window behind one button, never the whole history up front", async () => {
    const history = Array.from({ length: 30 }, (_, i) => ({ id: `d-${i}`, stack_id: "s-1", image: `api:build-${30 - i}`, status: "healthy", created_at: "2026-09-28T10:00:00Z" }));
    jest.mocked(api.get).mockImplementation((url: string) => {
      if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
      if (url === "/api/workspaces/ws-1/me") return Promise.resolve(me);
      if (url === "/api/stacks/s-1") return Promise.resolve(stack);
      if (url.startsWith("/api/stacks/s-1/stats")) return Promise.reject(new Error("no samples"));
      if (url === "/api/stacks/s-1/ownership") return Promise.resolve({ stack_id: "s-1", owner: "", rules: [], codeowners: false });
      if (url.startsWith("/api/stacks/s-1/errors")) return Promise.resolve(errors);
      if (url.startsWith("/api/permissions/explain")) return Promise.resolve({ effective: explained });
      if (!url.startsWith("/api/stacks/s-1/deploys?")) return Promise.resolve([]);
      const offset = Number(/offset=(\d+)/.exec(url)?.[1]);
      return Promise.resolve({ items: history.slice(offset, offset + 25), total: 30, last_healthy: history[0] });
    });
    await renderScreen();

    expect(await screen.findByText("build-6")).toBeTruthy();
    expect(screen.queryByText("build-5")).toBeNull();
    await userEvent.press(screen.getByRole("button", { name: "Show 5 older" }));

    expect(await screen.findByText("build-1")).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith("/api/stacks/s-1/deploys?limit=25&offset=25");
    expect(screen.queryByRole("button", { name: /older/ })).toBeNull();
  });
});

describe("StackScreen changed-secret notice", () => {
  test("names the changed variables to a viewer who cannot deploy, with no Redeploy", async () => {
    stack = { ...baseStack, secrets_changed: ["DB_PASSWORD", "API_KEY"] };
    me = { role_name: "Client", permissions: ["stacks:read"], show_locked_actions: false };
    await renderWithLatest("healthy");

    expect(await screen.findByText("DB_PASSWORD, API_KEY changed since the last deploy")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Redeploy" })).toBeNull();
  });

  test("carries the one Redeploy, which opens the sheet, for a viewer who may deploy", async () => {
    stack = { ...baseStack, secrets_changed: ["DB_PASSWORD"] };
    await renderWithLatest("healthy");

    expect(await screen.findByText("DB_PASSWORD changed since the last deploy")).toBeTruthy();
    expect(await screen.findAllByRole("button", { name: "Redeploy" })).toHaveLength(1);
    await userEvent.press(screen.getByRole("button", { name: "Redeploy" }));

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/deploys/redeploy", params: { stackId: "s-1", image: "api:2" } });
  });

  test.each([[baseStack], [{ ...baseStack, secrets_changed: [] }]])("shows no notice when the stack lists no changed variable (%j)", async (listed) => {
    stack = listed;
    await renderWithLatest("healthy");

    expect(await screen.findByText("Deploy history")).toBeTruthy();
    expect(screen.queryByText(/changed since the last deploy/)).toBeNull();
  });
});
