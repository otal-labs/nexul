import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ContextAwareConfirmation } from "react-confirm";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ProjectServices } from "@/components/project/ProjectServices";
import { api } from "@/api/client";
import type { ServiceDef } from "@/models/Service";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { asViewer, memberWho } from "@/test/viewer";

const DOOR_2 = ["projects:read", "stacks:read", "projects:create", "projects:write", "stacks:write", "deploys:write"];
const viewer = vi.hoisted(() => ({ permissions: [] as string[], showLocked: false }));

beforeEach(() => {
  viewer.permissions = DOOR_2;
  viewer.showLocked = false;
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const services: ServiceDef[] = [
  { id: "svc-1", project_id: "p-1", name: "api", target: "10.0.0.1:22", strategy: "compose" } as ServiceDef,
];

const runners = [
  { id: "r1", name: "instance", connected: true, last_seen: "2026-09-03T00:00:00Z", running_job: null, version: "0.1.0" },
];

const repo = (full: string, role = "app") => {
  const [owner, name] = full.split("/");
  return { owner, name, full_name: full, connector_id: "github", role };
};

const renderServices = (list: ServiceDef[] = services, repos: unknown[] = [], orphaned: unknown = { items: [], total: 0 }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  vi.mocked(api.get).mockImplementation(
    asViewer(memberWho(viewer.permissions, viewer.showLocked), (url: string) => {
      if (url === "/api/stacks") return list;
      if (url === "/api/stacks/orphaned") return orphaned;
      if (url === "/api/runners") return runners;
      if (url === "/api/projects/p-1/repos") return repos;
      return [];
    }),
  );
  return render(
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <MemoryRouter>
        <ProjectServices projectId="p-1" />
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
});

describe("ProjectServices", () => {
  it("lists services scoped to the project", async () => {
    renderServices();
    expect(await screen.findByRole("link", { name: /api/ })).toHaveAttribute("href", "/acme/stacks/svc-1");
  });

  it("New service opens the project wizard at the repository step, project preselected, as a service beside any setup", async () => {
    renderServices([]);
    expect(await screen.findByRole("link", { name: /new service/i })).toHaveAttribute(
      "href",
      "/acme/wizard/project/repository?project=p-1&add=1",
    );
  });

  it("offers to deploy each attached repository no service builds from, never the tests repository", async () => {
    const deployed = { ...services[0]!, build_source: { repo_owner: "acme", repo_name: "api" } };
    renderServices([deployed], [repo("acme/api"), repo("acme/portal"), repo("acme/e2e", "tests")]);

    expect(await screen.findByRole("link", { name: /^deploy$/i })).toHaveAttribute(
      "href",
      "/acme/wizard/project/repository?project=p-1&add=1&repo=acme%2Fportal",
    );
    expect(screen.getByText("acme/portal")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: /^deploy$/i })).toHaveLength(1);
  });

  it("puts a waiting repository where the empty line was", async () => {
    renderServices([], [repo("acme/portal")]);
    expect(await screen.findByText("Attached, not deployed yet")).toBeInTheDocument();
    expect(screen.queryByText(/No services yet/)).not.toBeInTheDocument();
  });

  it("shows no repository as waiting to someone who can't read stacks, whose service list is always empty", async () => {
    viewer.permissions = ["projects:read", "projects:write", "stacks:write", "deploys:write"];
    renderServices([], [repo("acme/portal")]);
    expect(await screen.findByText(/No services yet/)).toBeInTheDocument();
    expect(screen.queryByText("Attached, not deployed yet")).not.toBeInTheDocument();
  });

  it("lists the branch copies whose stack is gone, and tears one down without promising that a push brings it back", async () => {
    viewer.permissions = [...DOOR_2, "stacks:delete"];
    const copy = { id: "copy-1", project_id: "p-1", name: "shop-feature-x", branch: "feature/x", machine: "edge-1", derived_from: "gone", hostnames: ["x.example.com"] };
    renderServices([], [], { items: [copy], total: 120 });
    const section = await screen.findByRole("region", { name: "Copies without a stack" });
    expect(section).toHaveTextContent("branch feature/x on edge-1");
    expect(section).toHaveTextContent("Showing 1 of 120.");
    await userEvent.click(within(section).getByRole("button", { name: "Tear down" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Volumes stay on the machine.");
    expect(dialog).not.toHaveTextContent("next push");
    await userEvent.click(within(dialog).getByRole("button", { name: "Tear down" }));
    expect(api.delete).toHaveBeenCalledWith("/api/stacks/copy-1");
  });

  it("hides New service and unlinks the cards without projects:write and stacks:read", async () => {
    viewer.permissions = [];
    renderServices();
    expect(await screen.findByText("api")).toBeInTheDocument();
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("locks New service with the first thing its door needs that a role lacks, when a role shows locked actions", async () => {
    viewer.permissions = ["projects:read", "stacks:read", "projects:create", "projects:write", "deploys:write"];
    viewer.showLocked = true;
    renderServices([]);
    const locked = await screen.findByRole("button", { name: "New service" });
    expect(locked).toHaveAttribute("aria-disabled", "true");
    expect(locked).toHaveAccessibleDescription("Your role can't add a service");
    expect(screen.queryByRole("link", { name: /new service/i })).not.toBeInTheDocument();
  });
});
