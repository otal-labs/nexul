import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react-native";

import type { PlayTraces } from "@nexul/client-core/playTraces";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { PlayTracesScreen } from "@/components/plays/PlayTracesScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }) }));

notifyManager.setScheduler((callback) => callback());

const off: PlayTraces = { enabled: false, available: true, sent: 0, dropped: { queue_full: 0, unreachable: 0, switched_off: 0 } };
let traces: PlayTraces;

const renderScreen = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <PlayTracesScreen />
    </QueryClientProvider>,
  );
  return screen.findByRole("switch", { name: "Send play runs as traces" });
};

beforeEach(() => {
  traces = off;
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.put).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "u-1" }, instance_owner: true, instance_permissions: ["instance:read", "instance:write"] };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Owner", permissions: [], show_locked_actions: false };
    if (url === "/api/instance/play-traces") return traces;
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("PlayTracesScreen", () => {
  test("a refused save puts the switch back off and says why", async () => {
    jest.mocked(api.put).mockRejectedValue(new ApiError(409, { message: "this instance keeps no logs, so there is nowhere to send traces" }, "PUT failed: 409"));
    const toggle = await renderScreen();
    await waitFor(() => expect(toggle).toBeEnabled());

    await act(async () => fireEvent(toggle, "valueChange", true));

    expect(await screen.findByText("this instance keeps no logs, so there is nowhere to send traces")).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Send play runs as traces" }).props.value).toBe(false);
  });

  test("an instance with no log store can't turn it on, and says so", async () => {
    traces = { ...off, available: false };
    const toggle = await renderScreen();

    expect(screen.getByText("This instance keeps no logs, so there is nowhere to send traces.")).toBeTruthy();
    expect(toggle).toBeDisabled();
  });

  test("turning it on shows what the server answers it has sent and dropped", async () => {
    jest.mocked(api.put).mockResolvedValue({ ...off, enabled: true, sent: 3, dropped: { queue_full: 0, unreachable: 1, switched_off: 0 } });
    const toggle = await renderScreen();
    await waitFor(() => expect(toggle).toBeEnabled());

    await act(async () => fireEvent(toggle, "valueChange", true));

    expect(api.put).toHaveBeenCalledWith("/api/instance/play-traces", { enabled: true });
    expect(await screen.findByText("3 sent · 1 dropped")).toBeTruthy();
    expect(screen.getByText(/^1 not taken by the log store/)).toBeTruthy();
  });
});
