import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ActiveRunLine } from "@/components/plays/ActiveRunLine";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Trail } from "@/models/Trail";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ push: jest.fn() }) }));

notifyManager.setScheduler((callback) => callback());

let runs: Trail[];

const run = (over: Partial<Trail>): Trail => ({
  id: "r-1", workspace_id: "ws-1", play_id: "pl-1", play_label: "Fix with AI", target_type: "ticket", target_id: "t-1", project_id: "p-1",
  starter_id: "u-alice", custom_instructions: "", state: "running", started_at: new Date().toISOString(), ended_at: null, last_error: "", activity: [],
  ...over,
});

const renderLine = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <ActiveRunLine targetType="ticket" targetId="t-1" tab="board" />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/plays/runs?target_type=ticket&target_id=t-1&steps=last") return runs;
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/people") return { people: [{ user_id: "u-alice", login: "alice", display_name: "Alice", avatar_url: "" }] };
    throw new Error(`unexpected GET ${url}`);
  });
});

test("shows nothing when the runs can't be read", async () => {
  jest.mocked(api.get).mockRejectedValue(new Error("offline"));
  await renderLine();

  expect(screen.queryByRole("button")).toBeNull();
});

test("names the running play and its starter, and clears when a frame ends the run", async () => {
  runs = [run({ state: "running" }), run({ id: "r-0", play_label: "Triage with AI", state: "done" })];
  const client = await renderLine();
  expect(await screen.findByText("Fix with AI is working on this ticket")).toBeTruthy();
  expect(await screen.findByText(/Run started by Alice/)).toBeTruthy();

  await act(async () =>
    dispatch(client)({
      topic: "play.run",
      type: "direct",
      payload: { trail_id: "r-1", play_id: "pl-1", target_type: "ticket", target_id: "t-1", state: "done", activity: null, question: null, ended_at: new Date().toISOString(), last_error: "" },
    }),
  );

  expect(screen.queryByRole("button")).toBeNull();
});

test("names a starter who has left the workspace in words", async () => {
  runs = [run({ starter_id: "u-gone" })];
  await renderLine();

  expect(await screen.findByText(/Run started by a former member/)).toBeTruthy();
});

test("says a run stopped on a question is waiting for an answer", async () => {
  runs = [run({ state: "waiting" })];
  await renderLine();

  expect(await screen.findByText("Fix with AI is waiting for an answer")).toBeTruthy();
});
