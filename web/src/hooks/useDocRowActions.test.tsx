import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "zustand";

import { api } from "@/api/client";
import { RowActions } from "@/components/listpane/RowActions";
import { useDocRowMenus } from "@/hooks/useDocRowActions";
import type { DocListItem } from "@/models/Doc";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const doc = (archived: boolean): DocListItem => ({
  id: "d-1",
  project_id: "p-1",
  folder_id: "f-1",
  title: "Runbook",
  version: 1,
  archived,
  locked: false,
  can_open: true,
  created_at: "",
  updated_at: "",
});

const Row = ({ item }: { item: DocListItem }) => <RowActions itemLabel={item.title} {...useDocRowMenus(item.project_id)(item, false)} />;

const renderRow = (item: DocListItem, permissions: string[]) => {
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions } };
    if (url === "/api/permissions/explain") return { data: { effective: [] } };
    return { data: [] };
  });
  renderWithClient(
    <MemoryRouter>
      <Row item={item} />
    </MemoryRouter>,
  );
};

describe("a doc row's archive actions", () => {
  beforeEach(() => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    vi.mocked(api.post).mockReset().mockResolvedValue({ data: doc(false) });
  });

  it("restores an archived doc from its menu", async () => {
    const user = userEvent.setup();
    renderRow(doc(true), ["docs:write"]);

    await user.click(screen.getByRole("button", { name: "More actions for Runbook" }));
    await user.click(await screen.findByRole("menuitem", { name: "Restore" }));

    expect(api.post).toHaveBeenCalledWith("/api/docs/d-1/restore");
    expect(screen.queryByRole("menuitem", { name: "Archive" })).not.toBeInTheDocument();
  });

  it("archives a live doc from its menu", async () => {
    const user = userEvent.setup();
    renderRow(doc(false), ["docs:write"]);

    await user.click(screen.getByRole("button", { name: "More actions for Runbook" }));
    await user.click(await screen.findByRole("menuitem", { name: "Archive" }));

    expect(api.post).toHaveBeenCalledWith("/api/docs/d-1/archive");
  });

  it("offers neither to someone who can't write docs", async () => {
    const user = userEvent.setup();
    renderRow(doc(true), ["docs:read"]);

    await user.click(screen.getByRole("button", { name: "More actions for Runbook" }));
    await screen.findByRole("menuitem", { name: "Pin" });

    expect(screen.queryByRole("menuitem", { name: "Restore" })).not.toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Archive" })).not.toBeInTheDocument();
  });
});

// The list drops a deleted doc's row before the delete is done, so the way back can't hang on the row.
it("goes back to the list when the open doc is deleted from its row, whose row is gone by then", async () => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: ["docs:delete"] } };
    if (url === "/api/permissions/explain") return { data: { effective: [] } };
    return { data: [] };
  });
  const useListed = create(() => true);
  vi.mocked(api.delete).mockImplementation(async () => act(() => useListed.setState(false)));
  const List = () => {
    const listed = useListed();
    const menuOf = useDocRowMenus("p-1");
    return (
      <>
        <p>{useLocation().pathname}</p>
        {listed && <RowActions itemLabel="Runbook" {...menuOf(doc(false), true)} />}
      </>
    );
  };
  const user = userEvent.setup();
  renderWithClient(
    <MemoryRouter initialEntries={["/acme/docs/WEB/d-1"]}>
      <List />
    </MemoryRouter>,
  );

  await user.click(screen.getByRole("button", { name: "More actions for Runbook" }));
  await user.click(await screen.findByRole("menuitem", { name: "Delete" }));

  expect(await screen.findByText("/acme/docs")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "More actions for Runbook" })).not.toBeInTheDocument();
});
