import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { NewService, NewServicePlan } from "@nexul/client-core/newService";

import { ProjectWizardNewServicePage } from "@/pages/ProjectWizardNewServicePage";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { pickOption } from "@/test/pickOption";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), del: vi.fn(), errorMessage: vi.fn(() => "refused") }));

vi.mock("@/api/client", async () => {
  const { withOwner } = await import("@/test/viewer");
  return { api: { get: withOwner(mocks.get), post: mocks.post, delete: mocks.del }, errorMessage: mocks.errorMessage };
});
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const answers = { template: "acme/starter", owner: "acme", name: "orders", machine: "prod", path: "compose.yml" };
const account = { login: "acme", type: "organization" as const, avatar_url: "", access: "ready" as const };
const plan: NewServicePlan = {
  answers,
  account,
  notes: [],
  blocked: false,
  steps: [
    { kind: "repository", makes: "acme/orders, private, from acme/starter" },
    { kind: "stack", makes: "orders on prod, from compose.yml" },
  ],
};
const run = (repository: NewService["steps"][number], stack: NewService["steps"][number]): NewService => ({
  id: "n-1", project_id: "p-1", answers, steps: [repository, stack], created_at: "", updated_at: "",
});
let stored: NewService;
let access: object;

const renderPage = (query: string) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[`/acme/wizard/project/new-service?project=p-1${query}`]}>
        <Routes>
          <Route path="/acme/wizard/project/new-service" element={<ProjectWizardNewServicePage />} />
          <Route path="*" element={<div>another page</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  access = account;
  stored = run({ kind: "repository", status: "waiting" }, { kind: "stack", status: "waiting" });
  mocks.del.mockResolvedValue({});
  mocks.get.mockImplementation(async (url: string) => {
    if (url.endsWith("/accounts")) return { data: { accounts: [access] } };
    if (url.endsWith("/new-services")) return { data: { items: [] } };
    if (url.endsWith("/new-services/n-1")) return { data: stored };
    if (url === "/api/dns/zones") return { data: [] };
    return { data: [{ id: "m-1", name: "prod", stack_root: "/data", first_seen: "", last_seen: "", actions: ["machines:see", "machines:deploy"] }] };
  });
  mocks.post.mockReset();
  mocks.post.mockImplementation(async (url: string) => {
    if (url === "/api/repositories/scan") return { data: { default_branch: "main", env_keys: [], candidates: [{ kind: "compose", path: "compose.yml", name: "starter", services: [] }] } };
    if (url.endsWith("/plan")) return { data: { ...plan, account: access, blocked: access !== account } };
    if (url.endsWith("/run")) {
      stored = run({ kind: "repository", status: "done", ref: "acme/orders" }, { kind: "stack", status: "failed", error: "that name is taken on prod" });
      return { data: stored };
    }
    return { data: stored };
  });
});

const fill = async () => {
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Repository name"), "orders");
  await pickOption(user, "Machine", "prod");
  await user.click(screen.getByRole("button", { name: "Review" }));
  return user;
};

describe("ProjectWizardNewServicePage", () => {
  it("makes nothing before the review is accepted, then shows what stopped and carries on with the same run", async () => {
    renderPage("&template=acme%2Fstarter");
    const user = await fill();
    expect(await screen.findByText("acme/orders, private, from acme/starter")).toBeInTheDocument();
    expect(mocks.post.mock.calls.map((c) => c[0])).toEqual(["/api/repositories/scan", "/api/projects/p-1/new-services/plan"]);

    await user.click(screen.getByRole("button", { name: "Make it" }));
    expect(await screen.findByText("that name is taken on prod")).toBeInTheDocument();
    expect(mocks.post).toHaveBeenCalledWith("/api/projects/p-1/new-services", answers);
    expect(screen.queryByRole("button", { name: "Change answers" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Carry on" }));
    const urls = mocks.post.mock.calls.map((c) => c[0]);
    expect(urls.filter((u) => u === "/api/projects/p-1/new-services")).toHaveLength(1);
    expect(urls.filter((u) => u === "/api/projects/p-1/new-services/n-1/run")).toHaveLength(2);
  });

  it("says what the missing permission allows and where it is given, and doesn't offer to make it", async () => {
    access = { ...account, access: "account", page: "https://github.com/organizations/acme/settings/installations/1" };
    renderPage("&template=acme%2Fstarter");
    await fill();
    expect(await screen.findByText("Administration isn't accepted yet")).toBeInTheDocument();
    expect(screen.getByText(/also lets the App delete repositories/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Review it on GitHub/ })).toHaveAttribute("href", "https://github.com/organizations/acme/settings/installations/1");
    expect(await screen.findByText("acme/orders, private, from acme/starter")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Make it" })).toBeDisabled();
  });
});
