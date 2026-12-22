import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ReleaseActions } from "@/components/release/ReleaseActions";
import type { Release } from "@/models/Release";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { settle } from "@/test/viewer";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const release: Release = {
  id: "r-1", project_id: "p-1", name: "2.4", date: "", state: "planned", notes_doc_id: "", archived: false, created_by: "u-1", created_at: "", updated_at: "",
};
const notesPlay = { id: "play-notes", workspace_id: "ws-1", label: "Draft release notes", type: "doc", description: "", enabled: true, builtin_key: "draft-release-notes", repository: "app", can_run: true, can_write: true };

let plays: (typeof notesPlay)[];
let trails: object[];
let permissions: string[];

beforeEach(() => {
  plays = [notesPlay];
  trails = [];
  permissions = ["tickets:write", "tickets:delete", "plays:write", "docs:thread"];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.delete).mockReset().mockResolvedValue({ data: null });
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Owner", permissions, show_locked_actions: permissions.length > 0 } };
    if (url === "/api/workspaces/ws-1/plays/applicable") return { data: plays.filter((p) => p.enabled) };
    if (url === "/api/workspaces/ws-1/plays") return { data: plays };
    if (url === "/api/auth/me") return { data: { user: { id: "u-1" } } };
    if (url === "/api/plays/runs") return { data: trails };
    if (url === "/api/pairing/resolve") return { data: { ok: false, reason: "unpaired" } };
    if (url === "/api/pairing/presence") return { data: { computers: {} } };
    if (url === "/api/releases/r-1/tickets") return { data: { items: [], total: 3 } };
    return { data: [] };
  });
});

const show = (over: Partial<Release> = {}) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <ContextAwareConfirmation.ConfirmationRoot />
        <ReleaseActions release={{ ...release, ...over }} />
      </MemoryRouter>
    </QueryClientProvider>,
  );

describe("ReleaseActions", () => {
  it("offers only the list, and where to turn the notes play on, while the play is off", async () => {
    plays = [{ ...notesPlay, enabled: false }];
    show();
    expect(await screen.findByRole("button", { name: "List in a doc" })).toBeVisible();
    await userEvent.click(await screen.findByRole("button", { name: "Release actions" }));
    expect(await screen.findByRole("link", { name: "Turn on drafted notes" })).toHaveAttribute("href", expect.stringContaining("play-notes"));
    expect(screen.queryByRole("button", { name: "Draft notes" })).not.toBeInTheDocument();
  });

  it("has no menu for a viewer who could do nothing in it", async () => {
    permissions = [];
    plays = [];
    show();
    await settle();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("says a run is drafting, and opens the notes once it ended", async () => {
    trails = [{ id: "tr-1", play_id: "play-notes", play_label: "Draft release notes", state: "running", starter_id: "u-1", activity: [] }];
    const { unmount } = show({ notes_doc_id: "d-1" });
    expect(await screen.findByRole("button", { name: "Draft release notes" })).toHaveAttribute("title", "Open this run");
    expect(screen.getByRole("link", { name: "Open list" })).toBeVisible();
    unmount();

    trails = [{ id: "tr-1", play_id: "play-notes", play_label: "Draft release notes", state: "done", starter_id: "u-1", activity: [] }];
    show({ notes_doc_id: "d-1" });
    expect(await screen.findByRole("link", { name: "Open notes" })).toHaveAttribute("href", expect.stringContaining("/docs/d-1"));
    expect(await screen.findByRole("button", { name: "Draft again" })).toBeVisible();
  });

  it("makes no doc and starts no draft while the viewer has no computer to run it on, and says why", async () => {
    show();
    await waitFor(() => expect(screen.getByRole("button", { name: "Draft notes" })).toHaveAttribute("aria-description", "No computer is paired to run plays."));
    await userEvent.click(screen.getByRole("button", { name: "Draft notes" }));
    expect(api.post).not.toHaveBeenCalled();
  });

  it("deletes only after saying how many tickets it holds", async () => {
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Release actions" }));
    await userEvent.click(await screen.findByRole("button", { name: "Delete" }));
    expect(await screen.findByText(/The 3 tickets in it stay as they are/)).toBeVisible();
    expect(api.delete).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Delete release" }));
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith("/api/releases/r-1"));
  });
});
