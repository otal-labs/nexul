import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { BreakerRow } from "@/components/plays/BreakerRow";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import type { PlayBreaker } from "@/models/Play";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const breaker: PlayBreaker = {
  id: "b-1", workspace_id: "ws-1", project_id: "p-1", play_id: "pl-1", play_label: "Fix with AI", target_type: "ticket", target_id: "t-1",
  tripped: true, reason: "6 automatic runs in an hour", tripped_at: "2026-12-21T10:00:00Z", reset_by: "", reset_at: null,
};

let me: MyWorkspaceInfo;

const renderRow = async (developerId: string | undefined) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <BreakerRow breaker={breaker} developerId={developerId} first />
    </QueryClientProvider>,
  );
  await screen.findByText("Fix with AI stopped by its loop breaker");
  await waitFor(() => expect(client.getQueryData([getMyRoleKey, "ws-1"])).toBeDefined());
  return client;
};

beforeEach(() => {
  me = { role_name: "Developer", permissions: ["plays:run"], show_locked_actions: false };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "alice", login: "alice", name: "Alice" } };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("BreakerRow", () => {
  test("the ticket's developer may reset without autoplays:write, and a refused reset says why and keeps the row", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "Only the ticket's developer can reset it", code: "forbidden" }, "POST failed: 403"));
    await renderRow("alice");

    await userEvent.setup().press(await screen.findByRole("button", { name: "Reset Fix with AI's loop breaker" }));

    expect(api.post).toHaveBeenCalledWith("/api/plays/breakers/b-1/reset");
    expect(await screen.findByText("Only the ticket's developer can reset it")).toBeTruthy();
    expect(screen.getByText("6 automatic runs in an hour · runs you start still go")).toBeTruthy();
  });

  test("a member who is neither the ticket's developer nor an autoplays:write holder sees no Reset", async () => {
    await renderRow("bob");
    expect(screen.queryByRole("button", { name: /Reset/ })).toBeNull();
  });

  test("an autoplays:write holder resets a breaker on someone else's ticket", async () => {
    me = { ...me, permissions: ["autoplays:write"] };
    await renderRow("bob");
    expect(await screen.findByRole("button", { name: "Reset Fix with AI's loop breaker" })).toBeTruthy();
  });
});
