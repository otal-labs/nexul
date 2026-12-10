import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { AgentPickerList } from "@/components/ticket/AgentPickerList";
import type { PlayQueueItem } from "@/models/PlayQueue";
import type { Ticket } from "@/models/Ticket";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: () => "",
}));

const ticket = { id: "t-1", project_id: "p-1" } as Ticket;

const waiting = (over: Partial<PlayQueueItem>): Partial<PlayQueueItem> => ({
  id: "q-1", target_type: "ticket", target_id: "t-1", play_id: "play-fix", play_label: "Fix with AI", status: "queued", ...over,
});

const renderPicker = (items: Partial<PlayQueueItem>[]) => {
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { data: { user: { id: "u-me" } } };
    if (url === "/api/plays/queue") return { data: { items, breakers: [] } };
    return { data: [{ id: "play-fix", label: "Fix with AI", can_run: true }, { id: "play-test", label: "Test with AI", can_run: true }] };
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <AgentPickerList ticket={ticket} onPicked={() => {}} />
    </QueryClientProvider>,
  );
};

describe("AgentPickerList", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  });

  it.each([
    ["an auto play's run", waiting({ person_id: "u-me", moment: "ticket.entered_stage", auto_play_id: "ap-1" })],
    ["someone else's assignment", waiting({ person_id: "u-bob", moment: "ticket.assigned" })],
  ])("never offers to take back %s, nor marks its play", async (_name, item) => {
    renderPicker([item]);
    await screen.findByRole("button", { name: "Fix with AI" });
    expect(screen.queryByRole("button", { name: "No agent" })).toBeNull();
    expect(screen.getByRole("button", { name: "Fix with AI" })).toHaveAttribute("aria-pressed", "false");
  });

  it("marks the viewer's own waiting assignment and takes back only that run", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: waiting({ id: "q-mine", play_id: "play-test", play_label: "Test with AI" }) });
    renderPicker([waiting({ id: "q-mine", person_id: "u-me", moment: "ticket.assigned", play_id: "play-test", play_label: "Test with AI" })]);

    const noAgent = await screen.findByRole("button", { name: "No agent" });
    expect(screen.getByRole("button", { name: "Test with AI" })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(noAgent);
    expect(api.post).toHaveBeenCalledWith("/api/plays/queue/q-mine/cancel");
  });
});
