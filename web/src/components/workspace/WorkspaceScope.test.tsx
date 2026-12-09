import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { WorkspaceScope } from "@/components/workspace/WorkspaceScope";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return { ...actual, api: { get: vi.fn() } };
});

const acme = { id: "ws-1", name: "Acme", slug: "acme", created_at: "", updated_at: "" };

const renderAt = (path: string) => {
  const router = createMemoryRouter([{ path: "/:workspace", element: <WorkspaceScope />, children: [{ path: "inbox", element: <h1>Inbox</h1> }] }], {
    initialEntries: [path],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
};

describe("WorkspaceScope", () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
  });

  it("takes the page down once the list shows the stored workspace is no longer the viewer's", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [] });
    renderAt("/acme/inbox");

    expect(await screen.findByText(/not found/i)).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Inbox" })).toBeNull();
  });

  it("renders the stored workspace's page before the workspace list answers, so its reads start alongside the list's", () => {
    vi.mocked(api.get).mockReturnValue(new Promise(() => {}));
    renderAt("/acme/inbox");

    expect(screen.getByRole("heading", { name: "Inbox" })).toBeTruthy();
  });

  it("waits for the list on a workspace other than the stored one, since its id comes from the list", async () => {
    let answer: (value: { data: (typeof acme)[] }) => void = () => {};
    vi.mocked(api.get).mockReturnValue(new Promise((resolve) => (answer = resolve)));
    useWorkspaceStore.setState({ selectedWorkspaceId: "", selectedWorkspaceSlug: "acme" });
    renderAt("/acme/inbox");
    expect(screen.queryByRole("heading", { name: "Inbox" })).toBeNull();

    answer({ data: [acme] });
    expect(await screen.findByRole("heading", { name: "Inbox" })).toBeTruthy();
  });
});
