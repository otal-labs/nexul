import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ProjectWizardTemplatePage } from "@/pages/ProjectWizardTemplatePage";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { pickOption } from "@/test/pickOption";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), errorMessage: vi.fn(() => "refused") }));

vi.mock("@/api/client", async () => {
  const { withOwner } = await import("@/test/viewer");
  return { api: { get: withOwner(mocks.get), post: mocks.post }, errorMessage: mocks.errorMessage };
});
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const postgres = {
  id: "postgres",
  title: "PostgreSQL",
  description: "Relational database.",
  service: "postgres",
  port: 5432,
  images: ["postgres:18.7-alpine"],
  volumes: ["data"],
  backup: "Dump it with pg_dump.",
  first_steps: "Connect with the user.",
  variables: [
    { name: "POSTGRES_DB", label: "Database", default: "app" },
    { name: "POSTGRES_PASSWORD", label: "Password", secret: true },
    { name: "HOST_PORT", label: "Host port", optional: true },
  ],
};

const renderPage = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/acme/wizard/project/template?project=p-1"]}>
        <Routes>
          <Route path="/acme/wizard/project/template" element={<ProjectWizardTemplatePage />} />
          <Route path="*" element={<div>deploy page</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mocks.post.mockReset();
  mocks.get.mockImplementation(async (url: string) => {
    if (url === "/api/stacks/templates") return { data: [postgres] };
    return { data: [{ id: "m-1", name: "prod", stack_root: "/data/nexul", first_seen: "", last_seen: "", actions: ["machines:see", "machines:deploy"] }] };
  });
});

describe("ProjectWizardTemplatePage", () => {
  it("keeps the form when the server refuses, and sends only the filled values, so the server makes the password", async () => {
    mocks.post.mockRejectedValueOnce(new Error("taken"));
    mocks.post.mockResolvedValueOnce({ data: { id: "s-1", deploy: { id: "d-1", stack_id: "s-1" } } });
    const user = userEvent.setup();
    renderPage();

    await user.click(await screen.findByRole("button", { name: /PostgreSQL/ }));
    await user.clear(screen.getByLabelText("Database"));
    await pickOption(user, "Machine", "prod");
    await user.click(screen.getByRole("button", { name: "Create & deploy" }));
    expect(await screen.findByText("Database is required")).toBeInTheDocument();
    expect(mocks.post).not.toHaveBeenCalled();

    await user.type(screen.getByLabelText("Database"), "shop");
    await user.click(screen.getByRole("button", { name: "Create & deploy" }));
    await vi.waitFor(() => expect(mocks.post).toHaveBeenCalledTimes(1));
    expect(screen.getByLabelText("Database")).toHaveValue("shop");
    expect(mocks.post).toHaveBeenCalledWith("/api/stacks", {
      project_id: "p-1", name: "postgres", machine: "prod", strategy: "compose", template: "postgres", env: { POSTGRES_DB: "shop" }, deploy: true,
    });

    await user.click(screen.getByRole("button", { name: "Create & deploy" }));
    expect(await screen.findByText("deploy page")).toBeInTheDocument();
  });

  it("says the stack exists when its first deploy did not start, and then deploys that stack instead of making another", async () => {
    mocks.post.mockResolvedValueOnce({ data: { id: "s-1", name: "postgres", project_id: "p-1", deploy_error: "no runner can read 1Password references" } });
    mocks.post.mockResolvedValueOnce({ data: { id: "d-1", stack_id: "s-1" } });
    const user = userEvent.setup();
    renderPage();
    await user.click(await screen.findByRole("button", { name: /PostgreSQL/ }));
    await pickOption(user, "Machine", "prod");
    await user.click(screen.getByRole("button", { name: "Create & deploy" }));

    expect(await screen.findByText("postgres was created, but its first deploy did not start.")).toBeInTheDocument();
    expect(screen.getByText("no runner can read 1Password references")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Deploy postgres" }));
    expect(await screen.findByText("deploy page")).toBeInTheDocument();
    expect(mocks.post.mock.calls.map((call) => call[0])).toEqual(["/api/stacks", "/api/deploys"]);
  });
});
