import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { MachineScreen } from "@/components/runners/MachineScreen";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }), useLocalSearchParams: () => ({ id: "mc-1" }) }));

const GB = 1e9;
const metrics = (diskUsed: number, since?: string) => ({
  machine_id: "mc-1",
  from: "2026-12-17T10:00:00Z",
  step_seconds: 60,
  disk_used_percent: [null, 40, diskUsed],
  memory_used_percent: [null, 50, 50],
  latest: { minute: "2026-12-18T10:00:00Z", disk_used: diskUsed * GB, disk_total: 100 * GB, memory_used: 4 * GB, memory_total: 8 * GB },
  disk_alert: true,
  disk_limit_percent: 85,
  disk_window_minutes: 10,
  ...(since && { disk_alert_since: since }),
});

let answer: () => Promise<unknown>;
let client: QueryClient;

const renderScreen = () => {
  jest.mocked(api.get).mockReset();
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/machines") return Promise.resolve([{ id: "mc-1", name: "acme-box" }]);
    return answer();
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MachineScreen />
    </QueryClientProvider>,
  );
};

describe("MachineScreen", () => {
  test("a machine the viewer can no longer see reads as not found", async () => {
    answer = () => Promise.reject(new ApiError(403, { message: "forbidden" }, "GET failed: 403"));
    await renderScreen();

    expect(await screen.findByText("This machine doesn't exist or you can't see it.")).toBeTruthy();
  });

  test("shows the open disk episode, and a new sample frame redraws the share", async () => {
    answer = () => Promise.resolve(metrics(90, "2026-12-18T09:50:00Z"));
    await renderScreen();

    expect(await screen.findByText("acme-box")).toBeTruthy();
    expect(screen.getByText(/^Over 85% since /)).toBeTruthy();
    expect(screen.getByText("90%")).toBeTruthy();
    expect(screen.getByText("90 GB of 100 GB")).toBeTruthy();

    answer = () => Promise.resolve(metrics(70));
    await act(async () =>
      dispatch(client)({ topic: "machine.metrics_sampled", type: "event", payload: { machine_id: "mc-1", minute: "2026-12-18T10:01:00Z", disk_used_percent: 70 } }),
    );

    await waitFor(() => expect(screen.getByText("70%")).toBeTruthy());
    expect(screen.queryByText(/^Over 85%/)).toBeNull();
    expect(screen.getByText("Alerts when disk stays over 85% for 10 minutes")).toBeTruthy();
  });

  test("a grant change that takes the machine away turns the open screen into not found", async () => {
    answer = () => Promise.resolve(metrics(60));
    await renderScreen();
    expect(await screen.findByText("60%")).toBeTruthy();

    answer = () => Promise.reject(new ApiError(403, { message: "forbidden" }, "GET failed: 403"));
    await act(async () =>
      dispatch(client)({ topic: "access.grant.changed", type: "event", payload: { resource_type: "machine", resource_id: "mc-1" } }),
    );

    expect(await screen.findByText("This machine doesn't exist or you can't see it.")).toBeTruthy();
  });

  test("a deleted machine drops out of the cached list without refetching every machine", async () => {
    answer = () => Promise.resolve(metrics(60));
    await renderScreen();
    expect(await screen.findByText("acme-box")).toBeTruthy();

    await act(async () => dispatch(client)({ topic: "machine.deleted", type: "event", payload: { machine_id: "mc-1", name: "acme-box", user_ids: [] } }));

    await waitFor(() => expect(screen.queryByText("acme-box")).toBeNull());
    expect(jest.mocked(api.get).mock.calls.filter(([url]) => url === "/api/machines")).toHaveLength(1);
  });

  test("a machine with no samples in the last day says so instead of drawing empty charts", async () => {
    answer = () => Promise.resolve({ ...metrics(0), latest: null, disk_alert: false });
    await renderScreen();

    expect(await screen.findByText("No disk or memory samples from this machine in the last 24 hours.")).toBeTruthy();
    expect(screen.getByText("Disk alert off")).toBeTruthy();
    expect(screen.queryByText("Memory")).toBeNull();
  });
});
