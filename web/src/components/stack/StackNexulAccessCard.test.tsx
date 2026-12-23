import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { StackNexulAccessCard } from "@/components/stack/StackNexulAccessCard";
import type { StackNexulAccess } from "@/models/StackNexulAccess";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { makeStack } from "@/test/makeStack";
import { asOwner } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), delete: vi.fn() }));

vi.mock("@/api/client", () => ({ api: mocks, errorMessage: (e: Error) => e.message }));

const off: StackNexulAccess = { enabled: false, variable: "NEXUL_STACK_TOKEN", rights: [], tokens: [] };

const renderCard = (access: StackNexulAccess) => {
  const viewer = asOwner();
  mocks.get.mockImplementation((url: string) => (url === "/api/stacks/s-1/nexul-access" ? Promise.resolve({ data: access }) : viewer(url)));
  mocks.put.mockResolvedValue({ data: access });
  mocks.delete.mockResolvedValue({ data: undefined });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <StackNexulAccessCard stack={makeStack({ id: "s-1", project_id: "p-1" })} />
    </QueryClientProvider>,
  );
};

// The switch is another element once the viewer's permissions are read.
const enabledSwitch = async (name: string) => {
  await waitFor(() => expect(screen.getByRole("switch", { name })).toBeEnabled());
  return screen.getByRole("switch", { name });
};

beforeEach(() => {
  vi.clearAllMocks();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

it("is off until a right is switched on, and then gives that one alone", async () => {
  renderCard(off);
  const file = await enabledSwitch("File tickets");
  expect(file).not.toBeChecked();
  expect(screen.queryByRole("button", { name: "End access" })).toBeNull();
  await userEvent.setup().click(file);
  expect(mocks.put.mock.calls[0]).toEqual(["/api/stacks/s-1/nexul-access", { rights: ["tickets:write"], conversation_id: "" }]);
});

it("ends the access when its last right goes off", async () => {
  renderCard({ ...off, enabled: true, rights: ["docs:read"], granted_by: "alice" });
  expect(await screen.findByText(/Given by alice.*next deploy brings the first token/)).toBeInTheDocument();
  await userEvent.setup().click(await enabledSwitch("Read docs"));
  expect(mocks.delete).toHaveBeenCalledWith("/api/stacks/s-1/nexul-access");
  expect(mocks.put).not.toHaveBeenCalled();
});

it("says that nothing works while the account that gave the access is closed", async () => {
  const token = { id: "k-1", created_at: "2026-12-22T10:00:00Z", last_used_at: null };
  renderCard({ ...off, enabled: true, rights: ["docs:read"], granted_by: "alice", giver_closed: true, tokens: [token] });
  expect(await screen.findByText(/Stopped: alice has no active account/)).toBeInTheDocument();
  expect(screen.queryByText(/never more than they may do/)).toBeNull();
});
