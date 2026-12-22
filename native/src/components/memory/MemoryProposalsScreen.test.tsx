import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";
import type { MemoryProposal } from "@nexul/client-core/memoryProposal";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { MemoryProposalsScreen } from "@/components/memory/MemoryProposalsScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), delete: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

const proposal: MemoryProposal = {
  id: "mp-1",
  workspace_id: "ws-1",
  project_id: "p-1",
  ticket_id: "t-9",
  ticket_key: "CHK-9",
  title: "Restart the worker twice after a schema change",
  when_to_use: "Deploying the checkout stack",
  body: "The worker caches the old schema until its second restart.",
  evidence: "ERROR relation \"orders\" does not exist‮",
  proposed_via: "mcp",
  proposed_at: new Date().toISOString(),
  expires_at: "2027-01-02T09:00:00Z",
};

let me: MyWorkspaceInfo;
let open: MemoryProposal[];

const renderScreen = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryProposalsScreen projectId="p-1" />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  me = { role_name: "Developer", permissions: ["tickets:read", "memories:read", "memories:write"], show_locked_actions: false };
  open = [proposal];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockPush.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.delete).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/projects?workspace_id=ws-1") return [{ id: "p-1", name: "Checkout", prefix: "CHK" }];
    if (url === "/api/memories/proposals?project_id=p-1") return open;
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("MemoryProposalsScreen", () => {
  test("a refused accept shows the server's reason and keeps the proposal open", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(409, { message: "this proposal was already dismissed" }, "POST failed: 409"));
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: `Accept ${proposal.title}` }));

    expect(await screen.findByText(/already dismissed/)).toBeTruthy();
    expect(screen.getByText(proposal.title)).toBeTruthy();
  });

  // Hidden reordering characters in quoted evidence are shown as escapes, so what is read is what ran.
  test("shows the ticket, the lesson and the evidence with its hidden characters escaped", async () => {
    await renderScreen();

    expect(await screen.findByText("CHK-9")).toBeTruthy();
    expect(screen.getByText(proposal.body)).toBeTruthy();
    expect(screen.getByText('ERROR relation "orders" does not exist\\u202e')).toBeTruthy();
  });

  test.each([
    ["Accept", () => jest.mocked(api.post), "/api/memories/proposals/mp-1/accept"],
    ["Dismiss", () => jest.mocked(api.delete), "/api/memories/proposals/mp-1"],
  ])("%s decides the proposal and the list empties", async (verb, request, path) => {
    request().mockImplementation(async () => {
      open = [];
      return null;
    });
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: `${verb} ${proposal.title}` }));

    expect(request().mock.calls[0]?.[0]).toBe(path);
    expect(await screen.findByText("Nothing waits for a decision")).toBeTruthy();
  });

  test("a role that can't write memories is told so and asks the server for no proposals", async () => {
    me = { role_name: "Client", permissions: ["memories:read"], show_locked_actions: false };
    await renderScreen();

    expect(await screen.findByText("Not yours to decide")).toBeTruthy();
    expect(jest.mocked(api.get).mock.calls.map(([url]) => url)).not.toContain("/api/memories/proposals?project_id=p-1");
    expect(screen.queryByText(proposal.title)).toBeNull();
  });
});
