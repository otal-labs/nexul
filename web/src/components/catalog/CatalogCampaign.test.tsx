import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { CatalogCampaign } from "@/components/catalog/CatalogCampaign";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, put: mocks.put }, errorMessage: () => "boom" }));
vi.mock("@/hooks/useActionState", () => ({ useActionState: () => ({ state: "live" }) }));

beforeEach(() => {
  vi.clearAllMocks();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

const show = (campaigns: unknown[]) => {
  mocks.get.mockImplementation(async (url: string) => (url === "/api/projects/p-1/campaigns" ? { data: campaigns } : { data: [{ id: "play-1", label: "Add a runbook" }] }));
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <CatalogCampaign projectId="p-1" rule="runbook" failing={3} />
    </QueryClientProvider>,
  );
};

it("says how many tickets switching on files, and keeps the picked play when it does", async () => {
  mocks.put.mockResolvedValue({ data: [{ rule: "runbook", play_id: "play-1", play: "Add a runbook", enabled: true }] });
  show([{ rule: "runbook", play_id: "play-1", play: "Add a runbook", enabled: false }]);

  expect(await screen.findByText(/On files a ticket for 3 stacks now/)).toBeInTheDocument();
  const campaign = screen.getByRole("switch", { name: "Campaign for runbook" });
  await vi.waitFor(() => expect(campaign).toBeEnabled());
  await userEvent.click(campaign);

  expect(mocks.put).toHaveBeenCalledWith("/api/projects/p-1/campaigns/runbook", { play_id: "play-1", enabled: true });
  expect(await screen.findByText(/^On: each of these stacks has a ticket/)).toBeInTheDocument();
});

it("shows a picked play the viewer can't use instead of an empty picker", async () => {
  show([{ rule: "runbook", play_id: "play-hidden", play: "", enabled: true }]);
  expect(await screen.findByText("A play you can't use")).toBeInTheDocument();
});
