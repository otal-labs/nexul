import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent, waitFor } from "@testing-library/react-native";
import type { ReactElement } from "react";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { NowSection } from "@/components/plays/NowSection";
import { QueuedRunRow } from "@/components/plays/QueuedRunRow";
import { getMeKey } from "@/hooks/AuthHooks";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import type { PlayQueueItem, WorkspacePlay } from "@/models/Play";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ push: jest.fn() }) }));

const queued = (over: Partial<PlayQueueItem> = {}): PlayQueueItem =>
  ({
    id: "q-1", workspace_id: "ws-1", project_id: "p-1", play_id: "pl-1", play_label: "Fix with AI", target_type: "ticket", target_id: "t-1",
    person_id: "alice", status: "queued", reason: "computer_offline", queued_at: "2026-12-20T10:00:00Z", ...over,
  }) as PlayQueueItem;

let me: MyWorkspaceInfo;

const show = async (ui: ReactElement) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
  await waitFor(() => expect(client.getQueryData([getMyRoleKey, "ws-1"])).toBeDefined());
  await waitFor(() => expect(client.getQueryCache().findAll({ queryKey: [getMeKey] })[0]?.state.data).toBeDefined());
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
    if (url === "/api/plays/queued?workspace_id=ws-1") return [queued()];
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("QueuedRunRow", () => {
  test("the person the run lands on may cancel it without autoplays:write", async () => {
    jest.mocked(api.post).mockResolvedValue(queued({ status: "cancelled" }));
    await show(<QueuedRunRow item={queued()} title="Fix with AI" first />);

    await userEvent.setup().press(await screen.findByRole("button", { name: "Cancel Fix with AI" }));

    expect(api.post).toHaveBeenCalledWith("/api/plays/queue/q-1/cancel");
  });

  test("offers no Cancel on someone else's run without autoplays:write", async () => {
    await show(<QueuedRunRow item={queued({ person_id: "bob" })} title="Fix with AI" first />);
    expect(screen.queryByRole("button", { name: /Cancel/ })).toBeNull();
  });

  test("takes Cancel away once the run is being handed to a computer", async () => {
    const client = await show(<QueuedRunRow item={queued()} title="Fix with AI" first />);
    expect(await screen.findByRole("button", { name: "Cancel Fix with AI" })).toBeTruthy();

    await screen.rerender(
      <QueryClientProvider client={client}>
        <QueuedRunRow item={queued({ status: "dispatching" })} title="Fix with AI" first />
      </QueryClientProvider>,
    );

    expect(screen.queryByRole("button", { name: /Cancel/ })).toBeNull();
  });
});

test("Now lists a run queued on a play that has no auto play switched on", async () => {
  me = { ...me, permissions: ["plays:run", "autoplays:read"] };
  await show(<NowSection plays={[{ id: "pl-1", workspace_id: "ws-1", label: "Fix with AI", type: "ticket", running: 0, waiting: 0, auto_plays_on: 0 } as WorkspacePlay]} />);

  expect(await screen.findByRole("button", { name: "Fix with AI, open its ticket" })).toBeTruthy();
});

test("Now still lists what waits when an older server refuses the workspace's queue", async () => {
  me = { ...me, permissions: ["plays:run", "autoplays:read"] };
  const answer = jest.mocked(api.get).getMockImplementation()!;
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url.startsWith("/api/plays/queued?workspace_id=")) throw new ApiError(400, { message: "play id is required" }, "refused");
    if (url === "/api/plays/queued?play_id=pl-1") return [queued()];
    return answer(url);
  });
  await show(<NowSection plays={[{ id: "pl-1", workspace_id: "ws-1", label: "Fix with AI", type: "ticket", running: 0, waiting: 1, auto_plays_on: 1 } as WorkspacePlay]} />);

  expect(await screen.findByRole("button", { name: "Fix with AI, open its ticket" })).toBeTruthy();
});
