import { screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { WorkspaceOverview } from "@/components/home/WorkspaceOverview";
import type { DocListItem } from "@/models/Doc";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { asReader, settle } from "@/test/viewer";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: () => "error" }));

const doc = (title: string, updated: string, overrides: Partial<DocListItem> = {}): DocListItem => ({
  id: title, project_id: "p-1", folder_id: "", title, version: 1, archived: false, locked: false, can_open: true,
  created_at: "2026-01-01T00:00:00Z", updated_at: updated, ...overrides,
});

const docs = [
  doc("Oldest", "2026-01-01T00:00:00Z"),
  doc("Runbook", "2026-01-09T00:00:00Z"),
  doc("Archived", "2026-01-10T00:00:00Z", { archived: true }),
  doc("Hidden", "2026-01-10T00:00:00Z", { can_open: false }),
  doc("Spec", "2026-01-08T00:00:00Z"),
  doc("Notes", "2026-01-07T00:00:00Z"),
  doc("Brief", "2026-01-06T00:00:00Z"),
  doc("Plan", "2026-01-05T00:00:00Z"),
  doc("Roadmap", "2026-01-04T00:00:00Z"),
];

const nothingShipped = { tickets: [], tickets_total: 0, deploys: [], deploys_total: 0 };

const serving = (list: DocListItem[] | Error, shipped: unknown = nothingShipped) => (url: string) => {
  if (url === "/api/projects") return [{ id: "p-1", name: "Web", prefix: "WEB" }];
  if (url === "/api/projects/p-1/shipped") return shipped;
  if (url === "/api/docs" && list instanceof Error) throw list;
  if (url === "/api/docs") return list;
  return [];
};

const renderHome = (permissions: string[], list: DocListItem[] | Error = docs, shipped?: unknown) => {
  mocks.get.mockImplementation(asReader({ permissions }, serving(list, shipped)));
  renderWithClient(
    <MemoryRouter>
      <WorkspaceOverview />
    </MemoryRouter>,
  );
};

const docsRequested = () => mocks.get.mock.calls.some(([url]) => url === "/api/docs");

beforeEach(() => {
  mocks.get.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedProjectId: "p-1" });
});

it("leads to a first project while the workspace has none, and not once it has one", async () => {
  mocks.get.mockImplementation(asReader({ permissions: ["projects:create", "projects:write"] }, (url) => (url === "/api/projects" ? [] : serving(docs)(url))));
  const { unmount } = renderWithClient(
    <MemoryRouter>
      <WorkspaceOverview />
    </MemoryRouter>,
  );
  expect(await screen.findByRole("link", { name: "New project" })).toBeInTheDocument();
  unmount();
  renderHome(["projects:create", "projects:write"]);
  await settle();
  expect(screen.queryByText("No projects yet")).not.toBeInTheDocument();
});

describe("the workspace home's recently edited docs", () => {
  it("says so when the docs fail to load", async () => {
    renderHome(["docs:read"], new Error("boom"));
    const section = await screen.findByRole("region", { name: "Recently edited docs" });

    expect(await within(section).findByRole("alert")).toBeTruthy();
  });

  it("says in one sentence that there is nothing to open when every doc is archived or closed to the member", async () => {
    renderHome(["docs:read"], [doc("Archived", "2026-01-10T00:00:00Z", { archived: true }), doc("Hidden", "2026-01-10T00:00:00Z", { can_open: false })]);
    const section = await screen.findByRole("region", { name: "Recently edited docs" });

    expect(await within(section).findByText("No docs to open in Web yet.")).toBeTruthy();
  });

  it("leaves the section out and never reads the docs for a member without docs read", async () => {
    renderHome(["projects:read"]);
    await settle();

    expect(screen.queryByRole("region", { name: "Recently edited docs" })).toBeNull();
    expect(docsRequested()).toBe(false);
  });

  it("lists the six newest live docs the member can open, newest edit first, and counts the rest", async () => {
    renderHome(["docs:read"]);
    const section = await screen.findByRole("region", { name: "Recently edited docs" });
    await within(section).findByText("Runbook");

    expect(within(section).getAllByRole("link").map((a) => a.textContent)).toEqual([
      "Open docs",
      expect.stringContaining("Runbook"),
      expect.stringContaining("Spec"),
      expect.stringContaining("Notes"),
      expect.stringContaining("Brief"),
      expect.stringContaining("Plan"),
      expect.stringContaining("Roadmap"),
      "1 more in docs",
    ]);
  });
});

describe("the workspace home's shipped section", () => {
  it("links each shipped ticket by its key and each deploy to its page, and counts what the rows leave out", async () => {
    renderHome([], docs, {
      tickets: [{ id: "t-1", key: "WEB-12", number: 12, title: "Export to CSV", shipped_at: "2026-01-09T00:00:00Z", pull_requests: [{ owner: "acme", repo: "app", number: 7, title: "", state: "merged" }] }],
      tickets_total: 3,
      deploys: [{ id: "d-1", stack_id: "s-1", stack_name: "web", status: "failed", ref: "main", commit_sha: "abc1234def", at: "2026-01-09T00:00:00Z" }],
      deploys_total: 1,
    });
    const section = await screen.findByRole("region", { name: "Shipped this week" });

    const ticket = await within(section).findByRole("link", { name: /Export to CSV/ });
    expect(ticket).toHaveAttribute("href", "/acme/tickets/WEB-12");
    expect(ticket).toHaveTextContent("WEB-12 · #7 merged");
    const deploy = within(section).getByRole("link", { name: /Deploy failed/ });
    expect(deploy).toHaveAttribute("href", "/acme/stacks/s-1/deploys/d-1");
    expect(deploy).toHaveTextContent("Deploy failed · abc1234 · main");
    expect(section).toHaveTextContent("2 more tickets");
  });
});
