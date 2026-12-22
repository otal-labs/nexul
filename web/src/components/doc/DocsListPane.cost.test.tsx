import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { DocsListPane } from "@/components/doc/DocsListPane";
import { formatShortAgo } from "@/components/doc/docTime";
import type { DocListItem } from "@/models/Doc";
import type { Project } from "@/models/Project";
import { usePlayRunStore } from "@/stores/playRunStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: vi.fn() }));
// A row says its doc's age each time it draws, so the calls count the drawings.
vi.mock("@/components/doc/docTime", async (original) => {
  const real = await original<typeof import("@/components/doc/docTime")>();
  return { ...real, formatShortAgo: vi.fn(real.formatShortAgo) };
});

const folder = { id: "f-1", project_id: "p-1", parent_id: "", name: "Main", is_default: true, created_at: "", updated_at: "" };
const docs = (n: number): DocListItem[] =>
  Array.from({ length: n }, (_, i) => ({
    id: `d-${i}`, project_id: "p-1", folder_id: "f-1", title: `Doc ${i}`, version: 1, archived: false, locked: false, can_open: true,
    created_at: "2026-01-02T09:00:00Z", updated_at: `2026-0${1 + (i % 6)}-02T09:00:00Z`,
  }));

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: ["docs:read", "docs:write", "docs:lock", "docs:delete", "docs:clone"] } };
    if (url.includes("folders")) return { data: [folder, { ...folder, id: "f-2", name: "Guides", is_default: false }] };
    if (url === "/api/plays/runs/active") return { data: { active: {} } };
    return { data: [] };
  });
});

const renderPane = (count: number) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <DocsListPane docs={docs(count)} project={{ id: "p-1", workspace_id: "ws-1", name: "Acme", prefix: "ACM" } as Project} selectedId={undefined} search="" onSearch={() => undefined} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return client;
};

const costOf = async (count: number) => {
  const formatters = vi.spyOn(Intl, "DateTimeFormat");
  const client = renderPane(count);
  expect(await screen.findAllByRole("link")).toHaveLength(count);
  const cost = { reads: client.getQueryCache().getAll().reduce((sum, query) => sum + query.getObserversCount(), 0), formatters: formatters.mock.calls.length };
  formatters.mockRestore();
  cleanup();
  return cost;
};

it("sets up its reads and date formats once, however many docs it lists", async () => {
  await costOf(5);
  expect(await costOf(60)).toEqual(await costOf(5));
});

it("draws only the row whose play started", async () => {
  renderPane(40);
  await screen.findAllByRole("link");
  await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/plays/runs/active", expect.anything()));
  await act(async () => undefined);
  vi.mocked(formatShortAgo).mockClear();

  act(() => usePlayRunStore.getState().applyFrame({ trail_id: "tr-1", play_id: "play-1", target_type: "doc", target_id: "d-7", state: "running", activity: null, ended_at: null, last_error: "" }));
  // Below 1024 a held doc also leads the list as "Needs attention", so it has two rows.
  expect(await screen.findAllByRole("img", { name: "Play running" })).toHaveLength(2);
  expect(formatShortAgo).toHaveBeenCalledTimes(2);
});
