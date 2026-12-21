import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AppState } from "react-native";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { DnsTrialBanner } from "@/components/DnsTrialBanner";
import { getDnsTrialsKey } from "@/hooks/DnsTrialHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const inMinutes = (minutes: number) => new Date(Date.now() + minutes * 60_000).toISOString();
const trial = { id: "tr-1", gateway_id: "gw-1", label: "Gateway acme-edge", state: "pending", deadline: inMinutes(5), created_at: inMinutes(-1) };

// dns:* sit on the account (auth/me), not in the workspace role.
const mockServer = (instancePermissions: string[], trials: unknown[]) =>
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url === "/api/workspaces/ws-1/me") return Promise.resolve({ role_name: "Member", permissions: [], show_locked_actions: false });
    if (url === "/api/auth/me") return Promise.resolve({ user: { id: "u-1" }, instance_permissions: instancePermissions, instance_owner: false });
    if (url === "/api/dns/trials") return Promise.resolve(trials);
    return Promise.reject(new Error(`unexpected ${url}`));
  });

const renderBanner = (client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) =>
  render(
    <QueryClientProvider client={client}>
      <DnsTrialBanner />
    </QueryClientProvider>,
  );

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  jest.mocked(api.post).mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

test("an account without dns:read never reads the trials", async () => {
  mockServer(["tickets:read"], [trial]);
  await renderBanner();

  const urls = () => jest.mocked(api.get).mock.calls.map(([url]) => url);
  await waitFor(() => expect(urls()).toContain("/api/auth/me"));
  await act(async () => {});
  expect(urls()).not.toContain("/api/dns/trials");
  expect(screen.queryByText(/is on trial/)).toBeNull();
});

test("a Keep the server refuses stays on screen with its reason", async () => {
  mockServer(["dns:read", "dns:write"], [trial]);
  jest.mocked(api.post).mockRejectedValue(new Error("Confirm a change from your own session"));
  await renderBanner();

  fireEvent.press(await screen.findByLabelText("Keep Gateway acme-edge"));

  expect(await screen.findByText("Confirm a change from your own session")).toBeTruthy();
  expect(api.post).toHaveBeenCalledWith("/api/dns/trials/tr-1/confirm");
  expect(screen.getByText(/is on trial/)).toBeTruthy();
});

test("a trial past its deadline offers no Keep, since the server is reverting it", async () => {
  mockServer(["dns:read", "dns:write"], [{ ...trial, deadline: inMinutes(-1) }]);
  await renderBanner();

  expect(await screen.findByText(/Reverting…/)).toBeTruthy();
  expect(screen.queryByLabelText("Keep Gateway acme-edge")).toBeNull();
});

test("the countdown stops ticking once every trial is reverting", async () => {
  mockServer(["dns:read", "dns:write"], [trial]);
  Object.assign(AppState, { currentState: "active" });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const started = jest.spyOn(global, "setInterval");
  const stopped = jest.spyOn(global, "clearInterval");
  await renderBanner(client);
  await screen.findByText(/Reverts in/);
  const seconds = () => started.mock.calls.filter(([, ms]) => ms === 1_000).length;
  expect(seconds()).toBe(1);
  const timer = started.mock.results[started.mock.calls.findIndex(([, ms]) => ms === 1_000)]?.value;

  await act(async () => client.setQueryData([getDnsTrialsKey], [{ ...trial, state: "reverting" }]));

  expect(await screen.findByText(/Reverting…/)).toBeTruthy();
  expect(stopped).toHaveBeenCalledWith(timer);
  expect(seconds()).toBe(1);
  started.mockRestore();
  stopped.mockRestore();
});
