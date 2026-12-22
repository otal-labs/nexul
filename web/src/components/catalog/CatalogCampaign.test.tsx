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
      <CatalogCampaign projectId="p-1" rule="runbook" />
    </QueryClientProvider>,
  );
};

it("says how many tickets switching on files and how many stacks it leaves out, and changes only the switch", async () => {
  mocks.put.mockResolvedValue({ data: [{ rule: "runbook", play_id: "play-1", play: "Add a runbook", enabled: true, failing: 3, left_out: 1 }] });
  show([{ rule: "runbook", play_id: "play-1", play: "Add a runbook", enabled: false, failing: 3, left_out: 1 }]);

  expect(await screen.findByText(/On files a ticket for 2 stacks now.*1 stack is left out, because not everyone who reads/)).toBeInTheDocument();
  const campaign = screen.getByRole("switch", { name: "Campaign for runbook" });
  await vi.waitFor(() => expect(campaign).toBeEnabled());
  await userEvent.click(campaign);

  expect(mocks.put).toHaveBeenCalledWith("/api/projects/p-1/campaigns/runbook", { enabled: true });
  expect(await screen.findByText(/^On: 2 stacks failing this rule have a ticket/)).toBeInTheDocument();
});

it.each([
  [true, "On: a stack that starts failing this rule gets a ticket. 4 stacks are left out"],
  [false, "Off. On files a ticket for each stack that starts failing this rule. Nothing runs by itself. 4 stacks are left out"],
])("counts no stack when it can file for none now (on: %s)", async (enabled, text) => {
  show([{ rule: "runbook", play_id: "", play: "", enabled, failing: 4, left_out: 4 }]);
  expect(await screen.findByText(new RegExp(`^${text}`))).toBeInTheDocument();
});

it("shows a picked play the viewer can't use instead of an empty picker", async () => {
  show([{ rule: "runbook", play_id: "play-hidden", play: "", enabled: true, failing: 0, left_out: 0 }]);
  expect(await screen.findByText("A play you can't use")).toBeInTheDocument();
});
