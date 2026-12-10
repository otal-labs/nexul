import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { PlaysRailSection } from "@/components/play/PlaysRailSection";
import { playQueueFollower } from "@/hooks/PlayQueueHooks";
import type { PlayQueue } from "@/models/PlayQueue";
import type { Ticket } from "@/models/Ticket";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { followFrame } from "@/test/followFrame";
import { playQueue, queueItem } from "@/test/playQueueItem";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn((error: unknown) => (error as Error)?.message ?? "Something went wrong"),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const ticket = { id: "t-1", project_id: "p-1", status: "st-backlog", developer: "Alice", developer_id: "u-alice" } as Ticket;

const people = [
  { user_id: "u-alice", login: "alice", display_name: "Alice Moreau", avatar_url: "" },
  { user_id: "u-bob", login: "bob", display_name: "Bob Tanaka", avatar_url: "" },
];

// The viewer, their permissions, and the ticket's queue; no play applies to the ticket's stage.
const mockApi = (queue: () => PlayQueue, viewer = "u-bob", permissions: string[] = []) =>
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { data: { user: { id: viewer, login: people.find((p) => p.user_id === viewer)?.login } } };
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions } };
    if (url === "/api/workspaces/ws-1/people") return { data: { people } };
    if (url === "/api/plays/queue") return { data: queue() };
    return { data: [] };
  });

// Alice's run waits on both of her computers, each for its own reason; only she is told which.
const waiting = queueItem({
  reason: "no_computer_ready",
  waiting_on: [
    { computer_id: "c-laptop", name: "Laptop", why: "offline", text: "Laptop is offline" },
    { computer_id: "c-desk", name: "Workstation", why: "no_checkout", text: "Workstation doesn't have this project" },
  ],
});

const renderSection = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <PlaysRailSection ticket={ticket} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return client;
};

const offline = queueItem({ reason: "offline" });

beforeEach(() => {
  vi.resetAllMocks();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("PlaysRailSection auto play signals", () => {
  it("shows a queued run with whom it waits on and why, even when no play applies and the viewer cannot run plays", async () => {
    mockApi(() => playQueue({ items: [offline, queueItem({ id: "q-2", play_label: "Test with AI", person_id: "u-bob", reason: "ticket busy" })] }));
    renderSection();
    expect(await screen.findByRole("heading", { name: "Plays" })).toBeInTheDocument();
    expect(screen.getByText("Fix with AI queued")).toBeInTheDocument();
    expect(await screen.findByText("Alice Moreau · their computer is offline")).toBeInTheDocument();
    expect(screen.getByText("Bob Tanaka · ticket busy")).toBeInTheDocument();
  });

  it("leaves out runs that already started, skipped or didn't run", async () => {
    mockApi(() => playQueue({ items: [queueItem({ status: "started" }), queueItem({ id: "q-2", status: "skipped", decided_at: "2026-10-10T09:05:00Z" })] }));
    renderSection();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/plays/queue", expect.anything()));
    expect(screen.queryByRole("heading", { name: "Plays" })).not.toBeInTheDocument();
  });

  it("lets the person the run lands on cancel it", async () => {
    mockApi(() => playQueue({ items: [offline] }), "u-alice");
    vi.mocked(api.post).mockResolvedValue({ data: { ...offline, status: "cancelled" } });
    renderSection();
    await userEvent.click(await screen.findByRole("button", { name: "Cancel Fix with AI" }));
    expect(api.post).toHaveBeenCalledWith("/api/plays/queue/q-1/cancel");
  });

  it("offers Cancel to someone else only with autoplays:write", async () => {
    mockApi(() => playQueue({ items: [offline] }), "u-bob");
    renderSection();
    expect(await screen.findByText("Fix with AI queued")).toBeInTheDocument();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/auth/me"));
    expect(screen.queryByRole("button", { name: "Cancel Fix with AI" })).not.toBeInTheDocument();

    vi.resetAllMocks();
    mockApi(() => playQueue({ items: [offline] }), "u-bob", ["autoplays:write"]);
    renderSection();
    expect(await screen.findByRole("button", { name: "Cancel Fix with AI" })).toBeInTheDocument();
  });

  it("follows the queue live: a run queued after the page opened appears without a refresh", async () => {
    let queue = playQueue();
    mockApi(() => queue);
    const client = renderSection();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/plays/queue", expect.anything()));
    expect(screen.queryByText("Fix with AI queued")).not.toBeInTheDocument();

    queue = playQueue({ items: [offline] });
    await followFrame(playQueueFollower, "play.queued", offline, client);
    expect(await screen.findByText("Fix with AI queued")).toBeInTheDocument();
  });

  it("links the person a run waits on to the fix for their computer setup", async () => {
    mockApi(() => playQueue({ items: [queueItem({ reason: "expired_token" })] }), "u-alice");
    renderSection();
    expect(await screen.findByRole("link", { name: "Pair it again" })).toHaveAttribute("href", "/acme/agent?computers=");
  });

  it("says only what the gap is to anyone else, since the fix is in the run's person's own settings", async () => {
    mockApi(() => playQueue({ items: [queueItem({ reason: "expired_token" })] }), "u-bob");
    renderSection();
    expect(await screen.findByText(/the paired computer's session expired/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Pair it again" })).not.toBeInTheDocument();
  });

  it("names each computer the run waits on and why on its own line, its checkout fixed on the run rather than a link away", async () => {
    mockApi(() => playQueue({ items: [waiting] }), "u-alice");
    renderSection();
    expect((await screen.findByText(/Laptop is offline/)).textContent).toMatch(/^Alice .* · Laptop is offline$/);
    const last = screen.getByText(/Workstation doesn't have this project/);
    expect(within(last).queryByRole("link"), "WaitingCheckoutFix puts the fix under the run").not.toBeInTheDocument();
  });

  it("shows a tripped loop breaker and lets the ticket's developer reset it, though they lack autoplays:write", async () => {
    const breaker = {
      id: "b-1", workspace_id: "ws-1", project_id: "p-1", play_id: "play-1", play_label: "Fix with AI", target_type: "ticket" as const,
      target_id: "t-1", tripped: true, reason: "5 automatic runs in 24 hours", tripped_at: "2026-10-10T09:00:00Z", reset_by: "", reset_at: null,
    };
    mockApi(() => playQueue({ breakers: [breaker] }), "u-alice");
    vi.mocked(api.post).mockResolvedValue({ data: { ...breaker, tripped: false } });
    renderSection();
    expect(await screen.findByText("Fix with AI stopped by its loop breaker")).toBeInTheDocument();
    expect(screen.getByText("5 automatic runs in 24 hours · runs you start still go")).toBeInTheDocument();
    await userEvent.click(await screen.findByRole("button", { name: "Reset Fix with AI's loop breaker" }));
    expect(api.post).toHaveBeenCalledWith("/api/plays/breakers/b-1/reset");
  });
});
