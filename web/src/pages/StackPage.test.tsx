import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { Link, MemoryRouter, Route, Routes } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { getStackKey } from "@/hooks/StackHooks";
import { StackPage } from "@/pages/StackPage";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const access = vi.hoisted(() => ({ areas: ["projects", "topology", "editProjects", "editStacks", "editDeploys", "dns"] as string[] }));
vi.mock("@/hooks/AccessHooks", () => ({
  useSeesTeam: () => true,
  useAreaAccess: () => (area: string) => access.areas.includes(area),
  useHasInstancePermission: (value: string) => access.areas.includes(value.split(":")[0] ?? ""),
}));

beforeEach(() => {
  access.areas = ["projects", "topology", "editProjects", "editStacks", "editDeploys", "dns"];
});

// The Resources card has its own test; these page fixtures answer its stats read with no shape at all.
vi.mock("@/components/stack/ResourcesSection", () => ({ ResourcesSection: () => null }));

const manage = vi.hoisted(() => ({ stack: false }));
vi.mock("@/hooks/useCanManageAccess", () => ({ useCanManageAccess: (entity?: { type: string }) => entity?.type === "stack" && manage.stack }));

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), _delete: vi.fn() }));

// The viewer is an Owner with no rule on any item; every other read is the test's own.
vi.mock("@/api/client", async () => {
  const { withOwner } = await import("@/test/viewer");
  const { pagedDeploys } = await import("@/test/deployPages");
  return { api: { get: withOwner(pagedDeploys(mocks.get)), post: mocks.post, patch: mocks.patch, delete: mocks._delete }, errorMessage: () => "boom" };
});

const stack = {
  id: "stack-1",
  project_id: "proj-1",
  name: "api",
  slug: "api",
  machine: "instance",
  strategy: "compose",
  managed: true,
  created_at: "2026-08-12T09:00:00Z",
  updated_at: "2026-08-12T09:00:00Z",
};

const container = {
  id: "svc-1",
  stack_id: "stack-1",
  name: "api",
  declared: { image: "ghcr.io/oscar/api:v1" },
  container_name: "api-api-1",
  image: "ghcr.io/oscar/api:v1",
  status: "healthy",
  networks: [{ name: "api_default", address: "172.18.0.4" }],
  ports: ["8080:8080"],
};

const renderPage = (path = "/acme/stacks/stack-1") =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/acme/stacks/:stackId" element={<StackPage tab="overview" />} />
          <Route path="/acme/stacks/:stackId/deploys" element={<StackPage tab="deploys" />} />
          <Route path="/acme/stacks/:stackId/logs/:service?" element={<StackPage tab="logs" />} />
          <Route path="/acme/stacks/:stackId/settings/:section?" element={<StackPage tab="settings" />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

describe("StackPage", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  beforeEach(() => {
    vi.clearAllMocks();
    manage.stack = false;
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      if (url === "/api/stacks/stack-1/deploys") return Promise.resolve({ data: [] });
      if (url === "/api/stacks/stack-1/nexul-access") return Promise.resolve({ data: { enabled: false, variable: "NEXUL_STACK_TOKEN", rights: [], tokens: [] } });
      if (url === "/api/stacks/stack-1/database") return Promise.resolve({ data: null });
      if (url === "/api/connectors") return Promise.resolve({ data: [] });
      return Promise.resolve({ data: [] });
    });
  });

  it("offers Permissions… under ⋯ for whoever may set the stack's rules, and nothing to anyone else", async () => {
    const user = userEvent.setup();
    const { unmount } = renderPage();
    expect(await screen.findByRole("heading", { name: "api" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "More actions for api" })).not.toBeInTheDocument();
    unmount();

    manage.stack = true;
    renderPage();
    await user.click(await screen.findByRole("button", { name: "More actions for api" }));
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Permissions…"]);
    await user.click(screen.getByRole("menuitem", { name: "Permissions…" }));
    const dialog = await screen.findByRole("dialog", { name: "Permissions" });
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await vi.waitFor(() => expect(screen.queryByRole("dialog", { name: "Permissions" })).not.toBeInTheDocument());
  });

  it("leaves what was typed in one stack's settings behind when another stack opens", async () => {
    const answer = mocks.get.getMockImplementation()!;
    mocks.get.mockImplementation((url: string) => (/\/(ownership|checks)$/.test(url) ? Promise.resolve({ data: { rules: [], checks: [] } }) : answer(url)));
    const user = userEvent.setup();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    client.setQueryData([getStackKey, "stack-2"], { ...stack, id: "stack-2", name: "web" });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={["/acme/stacks/stack-1/settings/alerts"]}>
          <Link to="/acme/stacks/stack-2/settings/alerts">Next stack</Link>
          <Routes>
            <Route path="/acme/stacks/:stackId/settings/:section?" element={<StackPage tab="settings" />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    const saved = (await screen.findByLabelText<HTMLInputElement>("5xx above (%)")).value;
    await waitFor(() => expect(screen.getByLabelText("5xx above (%)")).toBeEnabled());
    await user.clear(screen.getByLabelText("5xx above (%)"));
    await user.type(screen.getByLabelText("5xx above (%)"), "42");

    await user.click(screen.getByRole("link", { name: "Next stack" }));

    expect(await screen.findByRole("heading", { name: "web" })).toBeInTheDocument();
    expect(screen.getByLabelText<HTMLInputElement>("5xx above (%)").value).toBe(saved);
  });

  it("shows a service that is down on its row, with when, how it exited and why, and no line on a service that is up", async () => {
    const down = { id: "out-1", service: "worker", container: "api-worker-1", started_at: "2026-10-01T10:42:00Z", exit_code: 137, oom: true, restart_count: 0 };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, outages: [down] } });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container, { ...container, id: "svc-2", name: "worker", container_name: "api-worker-1" }] });
      return Promise.resolve({ data: [] });
    });
    renderPage();
    const line = await screen.findByText(/^Down since \d\d:\d\d · exit 137 · out of memory$/);
    expect(line.closest("li")).toHaveTextContent("worker");
    expect(screen.getAllByText(/^Down since/)).toHaveLength(1);
  });

  it("shows a service that runs unhealthy on its row and in Health, with since when and why", async () => {
    const sick = { id: "h-1", service: "worker", container: "api-worker-1", started_at: "2026-10-01T10:42:00Z", output: "curl: (7) Failed to connect" };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, degraded: [sick] } });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container, { ...container, id: "svc-2", name: "worker", container_name: "api-worker-1", status: "healthy" }] });
      return Promise.resolve({ data: [] });
    });
    renderPage();
    const line = await screen.findByRole("link", { name: /^Unhealthy since \d\d:\d\d · curl: \(7\) Failed to connect$/ });
    expect(line).toHaveAttribute("href", expect.stringContaining("/stacks/stack-1/episodes/h-1"));
    expect(within(line.closest("li")!).getByText("worker")).toBeInTheDocument();
    expect(within(line.closest("li")!).queryByText("healthy")).not.toBeInTheDocument();
    const strip = screen.getByRole("region", { name: "Live status" });
    expect(within(strip).getByText("worker unhealthy")).toBeInTheDocument();
    expect(within(strip).queryByText("No issues")).not.toBeInTheDocument();
  });

  it("shows a service its first deploy left failing on a row of its own, not the row guessed before anything ran", async () => {
    const sick = { id: "h-1", service: "worker", container: "api-worker-1", started_at: "2026-10-01T10:42:00Z" };
    const guess = { id: "svc-1", stack_id: "stack-1", name: "api", declared: {}, status: "pending" };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, degraded: [sick] } });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [guess] });
      return Promise.resolve({ data: [] });
    });
    renderPage();
    expect(await screen.findByText("worker unhealthy")).toBeInTheDocument();
    const row = (await screen.findByRole("link", { name: /^Unhealthy since/ })).closest("li")!;
    expect(within(row).getByText("worker")).toBeInTheDocument();
    expect(within(row).queryByRole("link", { name: "Logs of worker" })).not.toBeInTheDocument();
    expect(screen.queryByText("pending")).not.toBeInTheDocument();
  });

  it("never calls a service up before a runner has reported it", async () => {
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container, { ...container, id: "svc-2", name: "worker", status: "pending" }] });
      return Promise.resolve({ data: [] });
    });
    renderPage();
    const strip = await screen.findByRole("region", { name: "Live status" });
    expect(await within(strip).findByText("No report yet")).toBeInTheDocument();
    expect(within(strip).getByText("1 of 2 up")).toBeInTheDocument();
    expect(within(strip).queryByText("No issues")).not.toBeInTheDocument();
  });

  it("reads the last deploy in deploy words, so a service that is down never sits beside a green Healthy", async () => {
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [{ ...container, status: "exited" }] });
      if (url === "/api/stacks/stack-1/deploys") {
        return Promise.resolve({ data: [{ id: "d-1", stack_id: "stack-1", service: "api", target: "instance", image: "ghcr.io/oscar/api:v1", status: "healthy", strategy: "compose", created_at: "2026-10-01T09:00:00Z", updated_at: "2026-10-01T09:01:00Z" }] });
      }
      return Promise.resolve({ data: [] });
    });
    renderPage();
    const cell = async (label: string) => within((await screen.findByText(label)).parentElement!);
    expect(await (await cell("Health")).findByText("api down")).toBeInTheDocument();
    expect(await (await cell("Last deploy")).findByText("Succeeded")).toBeInTheDocument();
    expect((await cell("Last deploy")).queryByText(/healthy/i)).not.toBeInTheDocument();
  });

  it("reads the error rate in Health: the open episode in the warning hue, a recovery in success, and nothing once the rule is off", async () => {
    const rule = { enabled: true, percent: 5, minutes: 5, min_requests: 20 };
    const episode = { id: "ep-1", stack_id: "stack-1", started_at: "2026-10-16T09:42:00Z", peak_percent: 7.24, requests: 400, errors: 29, limit_percent: 5, window_minutes: 5, min_requests: 20 };
    const serve = (extra: object) =>
      mocks.get.mockImplementation((url: string) => {
        if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, error_rate: rule, ...extra } });
        if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
        return Promise.resolve({ data: [] });
      });
    const health = async () => within((await screen.findByText("Health")).parentElement!);

    serve({ error_rate_episode: episode });
    const open = renderPage();
    expect((await health()).getByText("5xx 7.2% · 5 min")).toBeInTheDocument();
    expect((await health()).getByText(/^since \d\d:\d\d$/)).toBeInTheDocument();
    expect((await health()).queryByText("No issues")).not.toBeInTheDocument();
    expect(open.container.querySelector("section[aria-label='Live status'] .bg-warning-mark")).not.toBeNull();
    open.unmount();

    serve({ error_rate_recovered_at: "2026-10-16T09:52:00Z" });
    const recovered = renderPage();
    expect((await health()).getByText("5xx recovered")).toBeInTheDocument();
    expect(recovered.container.querySelector("section[aria-label='Live status'] .bg-success")).not.toBeNull();
    recovered.unmount();

    serve({ error_rate: { ...rule, enabled: false }, error_rate_episode: episode });
    renderPage();
    expect(await (await health()).findByText("No issues")).toBeInTheDocument();
    expect((await health()).queryByText(/^5xx/)).not.toBeInTheDocument();
  });

  it("puts Requests after Services on the overview for a stack with a hostname, and leaves it out otherwise", async () => {
    const counted = { counted: true, from: "2026-10-16T09:43:00.000Z", requests: Array.from({ length: 60 }, () => 5), errors_5xx: Array.from({ length: 60 }, () => 0) };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      if (url === "/api/stacks/stack-1/requests") return Promise.resolve({ data: counted });
      return Promise.resolve({ data: [] });
    });
    const { unmount } = renderPage();
    const titles = async () => (await screen.findAllByRole("heading", { level: 2 })).map((h) => h.textContent);
    await screen.findByText("requests in the last hour");
    expect(await titles()).toEqual(["Services", "Requests"]);
    unmount();

    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      if (url === "/api/stacks/stack-1/requests") return Promise.resolve({ data: { counted: false, from: "", requests: [], errors_5xx: [] } });
      return Promise.resolve({ data: [] });
    });
    renderPage();
    await screen.findByRole("heading", { name: "Services" });
    await vi.waitFor(() => expect(mocks.get).toHaveBeenCalledWith("/api/stacks/stack-1/requests"));
    expect(screen.queryByRole("heading", { name: "Requests" })).not.toBeInTheDocument();
  });

  it("an instance stack with no project has Topology as its parent crumb and offers no repository to attach", async () => {
    const gateway = { ...stack, project_id: "", name: "cloudflared-instance", slug: "cloudflared-instance", managed: false };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: gateway });
      return Promise.resolve({ data: [] });
    });
    renderPage();

    expect(await screen.findByRole("heading", { name: "cloudflared-instance" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Topology" })).toHaveAttribute("href", "/acme/topology");
    expect(screen.queryByRole("link", { name: /attach repository/i })).not.toBeInTheDocument();
  });

  it("shows the header with the strategy and runner facts, lists the tabs and lands on the overview", async () => {
    renderPage();
    await screen.findByRole("heading", { name: "api" });
    expect(screen.getByText("compose")).toBeInTheDocument();
    expect(screen.getByText("instance")).toBeInTheDocument();
    expect(screen.getByText("No deploys yet")).toBeInTheDocument();
    expect(screen.getByTitle("Slug: api")).toHaveTextContent("api");
    expect(screen.queryByRole("link", { name: /attach repository/i })).not.toBeInTheDocument();
    const tabs = screen.getByRole("tablist", { name: "Stack" });
    expect(within(tabs).getAllByRole("tab").map((tab) => tab.textContent)).toEqual(["Overview", "Deploys", "Jobs", "Vulnerabilities", "Settings"]);
    expect(within(tabs).getByRole("tab", { name: "Overview" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("button", { name: "Deploy" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Services" })).toBeInTheDocument();
  });

  it("offers a Logs tab and links each Services row to its logs for a viewer who can read them", async () => {
    access.areas = ["dns", "stackLogs"];
    renderPage();
    await screen.findByRole("heading", { name: "Services" });

    expect(screen.getByRole("tab", { name: "Logs" })).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "Logs of api" })).toHaveAttribute("href", "/acme/stacks/stack-1/logs/api");
  });

  it("says hostnames are not visible, not that there are none, to a viewer who may not read DNS", async () => {
    access.areas = ["stackLogs"];
    renderPage();
    const status = await screen.findByRole("region", { name: "Live status" });
    expect(within(status).getByText("Not visible to you")).toBeInTheDocument();
    expect(within(status).queryByText("None")).not.toBeInTheDocument();
  });

  it("offers no Logs entry or link without stacks:logs", async () => {
    renderPage();
    await screen.findByRole("heading", { name: "Services" });
    await screen.findByTitle(/^container api-api-1/);

    expect(screen.queryByRole("tab", { name: "Logs" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^Logs/ })).not.toBeInTheDocument();
  });

  it("shows Deploy unavailable with the reason on a compose stack with no repository and nothing to roll back to", async () => {
    const user = userEvent.setup();
    renderPage();
    const deploy = await screen.findByRole("button", { name: "Deploy" });
    expect(deploy).toHaveAttribute("aria-disabled", "true");
    await user.click(deploy);
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /redeploy/i })).not.toBeInTheDocument();
    await user.hover(deploy);
    expect((await screen.findAllByText(/has no repository to build from and nothing running to redeploy/i)).length).toBeGreaterThan(0);
  });

  it("redeploys the running image of a run stack without a repository", async () => {
    const user = userEvent.setup();
    mocks.post.mockResolvedValue({ data: { id: "d-9" } });
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, strategy: "run" } });
      if (url === "/api/stacks/stack-1/services") {
        return Promise.resolve({ data: [{ ...container, image: "cloudflare/cloudflared:latest" }] });
      }
      return Promise.resolve({ data: [] });
    });
    renderPage();
    await user.click(await screen.findByRole("button", { name: "Deploy" }));
    await user.click(await screen.findByRole("button", { name: "Redeploy" }));
    await vi.waitFor(() =>
      expect(mocks.post).toHaveBeenCalledWith("/api/deploys", {
        stack_id: "stack-1",
        image: "cloudflare/cloudflared:latest",
        ref: undefined,
      }),
    );
  });

  it("builds from a ref when a repository is attached", async () => {
    const user = userEvent.setup();
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") {
        return Promise.resolve({
          data: { ...stack, build_source: { repo_owner: "oscar97", repo_name: "api", branch: "main" } },
        });
      }
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      return Promise.resolve({ data: [] });
    });
    renderPage();
    await user.click(await screen.findByRole("button", { name: "Deploy" }));
    expect(await screen.findByRole("button", { name: /build & deploy/i })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /build & deploy ref/i })).toHaveValue("main");
    expect(screen.queryByRole("button", { name: "Redeploy" })).not.toBeInTheDocument();
  });

  it("hides the branch deploys section for a branch deployment", async () => {
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") {
        return Promise.resolve({ data: { ...stack, derived_from: "stack-0", branch: "feature/x" } });
      }
      return Promise.resolve({ data: [] });
    });
    renderPage("/acme/stacks/stack-1/settings/branches");
    await screen.findByRole("heading", { name: "api" });
    expect(screen.queryByRole("link", { name: "Branch deploys" })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Environment" })).toHaveAttribute("aria-current", "page");
  });

  it("hides the exposures section, and skips reading exposures, for a viewer who cannot read DNS", async () => {
    access.areas = ["projects", "topology"];
    renderPage("/acme/stacks/stack-1/settings/exposures");
    await screen.findByRole("heading", { name: "api" });
    expect(screen.queryByRole("link", { name: "Exposures" })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Environment" })).toHaveAttribute("aria-current", "page");
    expect(mocks.get).not.toHaveBeenCalledWith("/api/dns/exposures");
  });

  it("lists each service on one row: its image, its first hostname, the rest of its addresses behind a count, its container in the name's tooltip", async () => {
    const db = { ...container, id: "svc-2", name: "db", container_name: "api-db-1", image: "postgres:16", ports: ["5432/tcp"] };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container, db] });
      if (url === "/api/dns/exposures") {
        return Promise.resolve({ data: [{ id: "exp-1", hostname: "app.example.com", service_id: container.id, port: 8080 }] });
      }
      return Promise.resolve({ data: [] });
    });
    renderPage();

    const services = await screen.findByRole("region", { name: "Services" });
    expect(await within(services).findByRole("link", { name: "app.example.com" })).toHaveAttribute("href", "https://app.example.com");
    expect(within(services).getByRole("button", { name: "1 more address: api:8080 → host :8080" })).toHaveTextContent("+1");
    expect(within(services).getByText("db:5432")).toBeInTheDocument();
    expect(within(services).getByTitle(/^container api-db-1\s+db:5432/)).toHaveTextContent("db");
    expect(within(services).getAllByTitle("ghcr.io/oscar/api:v1")[0]).toHaveTextContent("api:v1");
    expect(within(services).getByText("2 services on api_default")).toBeInTheDocument();
  });

  it("names the one service that is down in Health, and counts them once there are several", async () => {
    const stopped = { ...container, id: "svc-2", name: "worker", image: "worker:1", status: "exited" };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container, stopped] });
      return Promise.resolve({ data: [] });
    });
    renderPage();

    const strip = await screen.findByRole("region", { name: "Live status" });
    expect(await within(strip).findByText("worker down")).toBeInTheDocument();
    expect(within(strip).queryByText("Services")).not.toBeInTheDocument();
  });

  it("says stopped, not down, for a service somebody stopped by hand", async () => {
    const stopped = { ...container, id: "svc-2", name: "worker", status: "stopped" };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container, stopped] });
      return Promise.resolve({ data: [] });
    });
    renderPage();

    const strip = await screen.findByRole("region", { name: "Live status" });
    expect(await within(strip).findByText("worker stopped")).toBeInTheDocument();
    expect(within(strip).queryByText("No issues")).not.toBeInTheDocument();
  });

  it("reads a service with an open outage as down even while the runner still sees it running", async () => {
    const outage = { id: "o-1", service: container.name, container: "c", started_at: "2026-08-12T09:00:00Z", exit_code: 137, oom: true, restart_count: 3 };
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, outages: [outage] } });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      return Promise.resolve({ data: [] });
    });
    renderPage();

    const strip = await screen.findByRole("region", { name: "Live status" });
    expect(await within(strip).findByText(`${container.name} down`)).toBeInTheDocument();
    expect(within(strip).queryByText("No issues")).not.toBeInTheDocument();
  });

  it("takes services listed at a deploy long ago as healthy while the machine's runner is connected, and says so when it is not", async () => {
    const serve = (reporting: boolean) =>
      mocks.get.mockImplementation((url: string) => {
        if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, reporting } });
        if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [{ ...container, observed_at: "2026-01-05T09:00:00Z" }] });
        return Promise.resolve({ data: [] });
      });
    serve(true);
    const connected = renderPage();
    expect(await screen.findByText("No issues")).toBeInTheDocument();
    expect(screen.queryByText(/observed/)).not.toBeInTheDocument();
    connected.unmount();

    serve(false);
    renderPage();
    expect(await screen.findByText("No recent report")).toBeInTheDocument();
  });

  describe("rollback", () => {
    const healthy = {
      id: "d-1",
      stack_id: "stack-1",
      service: "api",
      target: "instance",
      image: "",
      status: "healthy",
      strategy: "compose",
      created_at: "2026-08-12T09:00:00Z",
      updated_at: "2026-08-12T09:00:00Z",
    };
    const serve = (deploys: unknown[], shown: object = stack) =>
      mocks.get.mockImplementation((url: string) => {
        if (url === "/api/stacks/stack-1") return Promise.resolve({ data: shown });
        if (url === "/api/stacks/stack-1/deploys") return Promise.resolve({ data: deploys });
        return Promise.resolve({ data: [] });
      });
    const built = { ...healthy, commit: "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" };

    it("offers Rollback to the image of the last healthy deploy under Deploy", async () => {
      const user = userEvent.setup();
      serve([{ ...healthy, image: "ghcr.io/oscar/api:v1" }]);
      renderPage();

      await user.click(await screen.findByRole("button", { name: "Deploy" }));
      expect(await screen.findByRole("button", { name: "Rollback" })).toBeEnabled();
      expect(screen.getByText("Back to image")).toBeInTheDocument();
      expect(screen.getAllByTitle("ghcr.io/oscar/api:v1").length).toBeGreaterThan(0);
    });

    it("offers a run stack whose repository is gone its running image, and no Rollback to the commit it was built from", async () => {
      const user = userEvent.setup();
      mocks.get.mockImplementation((url: string) => {
        if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, strategy: "run" } });
        if (url === "/api/stacks/stack-1/deploys") return Promise.resolve({ data: { items: [built], total: 1, last_healthy: built, rollback_to: built } });
        if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
        return Promise.resolve({ data: [] });
      });
      renderPage();

      await user.click(await screen.findByRole("button", { name: "Deploy" }));
      expect(await screen.findByRole("button", { name: "Redeploy" })).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Rollback" })).not.toBeInTheDocument();
    });

    it("offers Rollback to the commit of a build, and says it is built again", async () => {
      const user = userEvent.setup();
      serve([built], { ...stack, build_source: { repo_owner: "acme", repo_name: "api", branch: "main" } });
      mocks.post.mockResolvedValue({ data: { ...healthy, id: "d-2" } });
      renderPage();

      await user.click(await screen.findByRole("button", { name: "Deploy" }));
      expect(await screen.findByText("1111111")).toBeInTheDocument();
      expect(screen.getByText("Builds that commit again if its image is gone. Settings stay as they are now.")).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Rollback" }));
      expect(mocks.post).toHaveBeenCalledWith("/api/stacks/stack-1/rollback");
    });

    it("says why there is no Rollback to a commit of another repository", async () => {
      const user = userEvent.setup();
      const refused = "commit 1111111 is of acme/old, and api builds from acme/api now";
      mocks.get.mockImplementation((url: string) => {
        if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, build_source: { repo_owner: "acme", repo_name: "api", branch: "main" } } });
        if (url === "/api/stacks/stack-1/deploys") return Promise.resolve({ data: { items: [built], total: 1, last_healthy: built, rollback_to: null, rollback_refused: refused } });
        return Promise.resolve({ data: [] });
      });
      renderPage();

      await user.click(await screen.findByRole("button", { name: "Deploy" }));
      expect(await screen.findByText(refused)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Rollback" })).not.toBeInTheDocument();
    });

    it("offers no Rollback to a build once the repository is gone", async () => {
      serve([built]);
      renderPage();

      await screen.findByRole("heading", { name: "api" });
      expect(screen.queryByRole("button", { name: "Rollback" })).not.toBeInTheDocument();
    });
  });

  it("shows an error display when the stack fails to load", async () => {
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.reject(new Error("boom"));
      return Promise.resolve({ data: [] });
    });
    renderPage();
    expect(await screen.findByRole("alert")).toBeInTheDocument();
  });

  it("offers to attach a repository for an unmanaged stack, linking with the stack id", async () => {
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: { ...stack, managed: false } });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      return Promise.resolve({ data: [] });
    });
    renderPage();
    const link = await screen.findByRole("link", { name: /attach repository/i });
    expect(link).toHaveAttribute("href", "/acme/wizard/project/repository?stack=stack-1");
  });

  it("deletes the stack from the danger zone after confirming", async () => {
    const user = userEvent.setup();
    mocks._delete.mockResolvedValue({ data: {} });
    renderPage("/acme/stacks/stack-1/settings/danger");

    await user.click(await screen.findByRole("button", { name: "Delete stack" }));
    const dialog = await screen.findByRole("dialog", { name: "Delete api?" });
    await user.click(within(dialog).getByRole("button", { name: "Delete stack" }));

    await vi.waitFor(() => expect(mocks._delete).toHaveBeenCalledWith("/api/stacks/stack-1"));
  });

  it("lists the hostname that will be released in the danger zone", async () => {
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      if (url === "/api/dns/exposures") {
        return Promise.resolve({
          data: [
            {
              id: "exp-1",
              gateway_id: "gw-1",
              hostname: "app.example.com",
              service_id: container.id,
              service: "api",
              port: 8080,
              zone_id: "z1",
              zone: "example.com",
              created_at: "2026-08-12T09:00:00Z",
              updated_at: "2026-08-12T09:00:00Z",
            },
          ],
        });
      }
      return Promise.resolve({ data: [] });
    });
    renderPage("/acme/stacks/stack-1/settings/danger");
    const dangerZone = await screen.findByRole("region", { name: "Danger zone" });
    expect(within(dangerZone).getByText("app.example.com")).toBeInTheDocument();
  });

  it("renders deploy history once deploys exist", async () => {
    vi.spyOn(Date, "now").mockReturnValue(new Date("2026-08-12T12:00:00Z").getTime());
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/stacks/stack-1") return Promise.resolve({ data: stack });
      if (url === "/api/stacks/stack-1/services") return Promise.resolve({ data: [container] });
      if (url === "/api/stacks/stack-1/deploys") {
        return Promise.resolve({
          data: [
            {
              id: "d-1",
              stack_id: "stack-1",
              service: "api",
              target: "instance",
              image: "ghcr.io/oscar/api:v1",
              status: "healthy",
              strategy: "compose",
              created_at: "2026-08-12T09:00:00Z",
              updated_at: "2026-08-12T09:00:00Z",
            },
          ],
        });
      }
      return Promise.resolve({ data: [] });
    });
    renderPage("/acme/stacks/stack-1/deploys");
    expect(await screen.findByRole("region", { name: "Deploys" })).toBeInTheDocument();
    expect(screen.getByRole("radiogroup", { name: "Show" })).toBeInTheDocument();
    expect(screen.getAllByTitle("ghcr.io/oscar/api:v1").length).toBeGreaterThan(0);
    expect(within(screen.getByRole("region", { name: "Live status" })).getByText("3h ago")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /^Deploys/ })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByText("d-1")).not.toBeInTheDocument();
  });

  it("drops the back link for a viewer without the projects area", async () => {
    access.areas = [];
    renderPage();
    expect(await screen.findByRole("heading", { name: "api" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /back to project/i })).not.toBeInTheDocument();
  });
});
