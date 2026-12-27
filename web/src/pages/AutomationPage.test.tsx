import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AutomationKind, AutomationVersionStatus } from "@/enums/Automation";
import { AutomationPage } from "@/pages/AutomationPage";
import { commandLine } from "@/test/commandLine";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get },
  errorMessage: () => "error",
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const automation = {
  id: "a1",
  name: "Ticket finished",
  description: "Moves a ticket to done",
  kind: AutomationKind.Default,
  enabled: true,
  subscriptions: ["ticket.pr_merged"],
  config_schema: { fields: [] },
  config_values: {},
  scopes: ["tickets:write"],
  host_id: null,
  created_at: "2026-08-01T00:00:00Z",
  updated_at: "2026-08-01T00:00:00Z",
};

const routeFor = (endpoints: Record<string, unknown>) => (url: string) => {
  for (const [path, data] of Object.entries(endpoints)) {
    if (url === path) return Promise.resolve({ data });
  }
  return Promise.reject(new Error(`unhandled GET ${url}`));
};

const renderPage = (endpoints: Record<string, unknown>, route = "/automations/a1") => {
  mocks.get.mockImplementation(routeFor(endpoints));
  return renderWithClient(
    <MemoryRouter initialEntries={[route]}>
      <Routes>
        <Route path="/automations/:id/:tab?" element={<AutomationPage />} />
      </Routes>
    </MemoryRouter>,
  );
};

describe("AutomationPage", () => {
  beforeEach(() => {
    mocks.get.mockReset();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  });

  const baseEndpoints = {
    "/api/automations/a1": automation,
    "/api/automations/a1/runs": [],
    "/api/workspaces/ws-1/me": { role_name: "Member", permissions: ["automations:write", "automations:delete", "machines:deploy"] },
    "/api/automations/a1/versions/diff": { active: null, pending: null },
    "/api/automation-hosts": [],
  };

  const pendingDiff = {
    active: { id: "v1", automation_id: "a1", sequence: 1, code: "a", pusher_id: "u1", status: AutomationVersionStatus.Active, created_at: "2026-08-01T00:00:00Z" },
    pending: { id: "v2", automation_id: "a1", sequence: 2, code: "b", pusher_id: "u1", status: AutomationVersionStatus.Pending, created_at: "2026-08-02T00:00:00Z" },
  };

  it("shows the run history error on the Runs tab", async () => {
    renderPage(Object.fromEntries(Object.entries(baseEndpoints).filter(([path]) => path !== "/api/automations/a1/runs")));

    expect(await screen.findByText("Ticket finished")).toBeInTheDocument();
    expect(await screen.findByText("error")).toBeInTheDocument();
  });

  it("leaves the delete action out of Settings without automations:delete", async () => {
    renderPage({ ...baseEndpoints, "/api/workspaces/ws-1/me": { role_name: "Viewer", permissions: [] } }, "/automations/a1/settings");

    expect(await screen.findByRole("tab", { name: "Settings", selected: true })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /delete automation/i })).not.toBeInTheDocument();
  });

  it("opens on Runs, then shows subscriptions on Versions and the delete action on Settings", async () => {
    const user = userEvent.setup();
    renderPage(baseEndpoints);

    expect(await screen.findByText("No runs yet. It runs when ticket.pr_merged arrives.")).toBeInTheDocument();
    expect(screen.queryByText("ticket.pr_merged")).not.toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Versions" }));
    expect(screen.getByText("ticket.pr_merged")).toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Settings" }));
    expect(await screen.findByRole("button", { name: /delete automation/i })).toBeInTheDocument();
  });

  const versionBodies = {
    "/api/automations/a1/versions/1": { version: 1, body: "return 1;" },
    "/api/automations/a1/versions/2": { version: 2, body: "return 2;" },
  };

  const summary = (version: number, status: AutomationVersionStatus) => ({
    id: `v${version}`, version, created_at: "2026-08-01T00:00:00Z", name: "", editor_ids: [], via: "", current: status === AutomationVersionStatus.Active, status,
  });
  const activeHistory = { "/api/automations/a1/history": { versions: [summary(1, AutomationVersionStatus.Active)], changes: [] } };
  const pendingHistory = {
    "/api/automations/a1/history": { versions: [summary(2, AutomationVersionStatus.Pending), summary(1, AutomationVersionStatus.Active)], changes: [] },
  };

  it("links the pending chip under the title to the Versions tab", async () => {
    const user = userEvent.setup();
    renderPage({ ...baseEndpoints, ...versionBodies, ...pendingHistory, "/api/automations/a1": { ...automation, pending_version: 2 }, "/api/automations/a1/versions/diff": pendingDiff });

    await user.click(await screen.findByText("#2 pending"));

    expect(await screen.findByRole("tab", { name: "Versions", selected: true })).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "#2 pending" })).toBeInTheDocument();
  });

  it("warns under the title when the pool holds references and its host has no ready manager for the workspace", async () => {
    const instance = { id: "h0", name: "instance", machine: "", os: "linux", arch: "amd64", version: "dev", connected: true, last_seen: "2026-08-01T00:00:00Z" };

    renderPage({
      ...baseEndpoints,
      "/api/automations/a1": { ...automation, workspace_id: "ws-1", pool_has_references: true },
      "/api/automation-hosts": [{ ...instance, managers: [{ workspace_id: "ws-1", manager: "op", state: "unreachable" }] }],
    });

    expect(await screen.findByText("Host can't resolve secret references")).toBeInTheDocument();
  });

  it("opens /versions on the pending diff alone, with every version listed beside it", async () => {
    renderPage({ ...baseEndpoints, ...versionBodies, ...pendingHistory, "/api/automations/a1/versions/diff": pendingDiff }, "/automations/a1/versions");

    expect(await screen.findByRole("heading", { name: "#2 pending" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "#1 active" })).not.toBeInTheDocument();
    expect(within(screen.getByRole("complementary", { name: "Versions" })).getAllByRole("button")).toHaveLength(2);
  });

  it("shows a custom automation's active code and how to change it when nothing is pending", async () => {
    renderPage(
      {
        ...baseEndpoints,
        ...versionBodies,
        ...activeHistory,
        "/api/automations/a1": { ...automation, kind: AutomationKind.Custom },
        "/api/automations/a1/versions/diff": { active: { ...pendingDiff.active, source: "return 1;" }, pending: null },
        "/api/auth/settings": { instance_url: "https://nexul.example.com" },
      },
      "/automations/a1/versions",
    );

    expect(await screen.findByText("return 1;")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Merge" })).not.toBeInTheDocument();
    expect(await screen.findByText(commandLine("bunx nexul pull a1"))).toBeInTheDocument();
  });

  it("pulls the pending version when it kept a source, so a push builds on it", async () => {
    renderPage(
      {
        ...baseEndpoints,
        ...versionBodies,
        ...pendingHistory,
        "/api/automations/a1": { ...automation, kind: AutomationKind.Custom },
        "/api/automations/a1/versions/diff": { active: pendingDiff.active, pending: { ...pendingDiff.pending, source: "return 2;" } },
        "/api/auth/settings": { instance_url: "https://nexul.example.com" },
      },
      "/automations/a1/versions",
    );

    expect(await screen.findByText(commandLine("bunx nexul pull a1 v2"))).toBeInTheDocument();
  });

  it("offers no pull when no version kept its source", async () => {
    renderPage(
      {
        ...baseEndpoints,
        ...versionBodies,
        ...activeHistory,
        "/api/automations/a1": { ...automation, kind: AutomationKind.Custom },
        "/api/automations/a1/versions/diff": { active: pendingDiff.active, pending: null },
        "/api/auth/settings": { instance_url: "https://nexul.example.com" },
      },
      "/automations/a1/versions",
    );

    expect(await screen.findByText(/No version kept its source/)).toBeInTheDocument();
    expect(screen.queryByText(/nexul pull/)).not.toBeInTheDocument();
  });

  it("keeps a shipped default's Delete off, since it comes back at the next start", async () => {
    renderPage(baseEndpoints, "/automations/a1/settings");

    expect(await screen.findByRole("button", { name: /delete automation/i })).toBeDisabled();
  });

  it("says so on the Versions tab when nothing was pushed", async () => {
    const user = userEvent.setup();
    renderPage(baseEndpoints);

    await screen.findByText("Ticket finished");
    await user.click(screen.getByRole("tab", { name: "Versions" }));

    expect(await screen.findByText("Nothing pushed yet.")).toBeInTheDocument();
  });
});
