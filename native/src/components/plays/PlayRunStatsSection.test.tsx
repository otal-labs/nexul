import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { PlayRunStatsSection } from "@/components/plays/PlayRunStatsSection";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

notifyManager.setScheduler((callback) => callback());

const window = (days: number, runs: number) => ({ days, runs, succeeded: runs - 1, redone: 0, failed: 1, stopped: 0, median_seconds: 250 });

const frame = (state: string, activity: object | null, playId = "pl-1") => ({
  topic: "play.run",
  type: "direct",
  payload: { trail_id: `r-${playId}`, play_id: playId, workspace_id: "ws-1", target_type: "ticket", target_id: "t-1", project_id: "p-1", state, activity, question: null, ended_at: null, last_error: "", starter_id: "u-alice" },
});

test("both windows read as the web's figures, and only a state move of one of its own runs refetches them", async () => {
  jest.mocked(api.get).mockResolvedValue({ week: window(7, 4), month: window(30, 12) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <PlayRunStatsSection workspaceId="ws-1" playId="pl-1" />
    </QueryClientProvider>,
  );

  expect(await screen.findByText("7 days · 4 runs · 75% succeeded · 1 failed · median 4m 10s")).toBeTruthy();
  expect(screen.getByText("30 days · 12 runs · 92% succeeded · 1 failed · median 4m 10s")).toBeTruthy();
  expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/plays/pl-1/stats");

  await act(async () => dispatch(client)(frame("running", null)));
  await act(async () => dispatch(client)(frame("running", { kind: "tool", summary: "Read the ticket" })));
  await act(async () => dispatch(client)(frame("done", null)));
  await act(async () => dispatch(client)(frame("failed", null, "pl-2")));

  expect(api.get).toHaveBeenCalledTimes(3);
});
