import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { NotificationDestination } from "@nexul/client-core/notificationDestinations";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DestinationScreen } from "@/components/destinations/DestinationScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), patch: jest.fn() } }));

let mockParams: Record<string, string> = {};
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: jest.fn() }),
  useLocalSearchParams: () => mockParams,
}));

const ops: NotificationDestination = {
  id: "nd-1",
  workspace_id: "ws-1",
  name: "#ops",
  kind: "slack",
  url_host: "hooks.example.com",
  events: ["deploy_failed"],
  project_id: "",
  enabled: true,
  owner_id: "u-1",
  owner_name: "alice",
  failures: 0,
  created_at: "2026-12-01T10:00:00Z",
};

let me: MyWorkspaceInfo;

const renderScreen = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DestinationScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  me = { role_name: "Admin", permissions: ["destinations:read", "destinations:write"], show_locked_actions: true };
  mockParams = { id: "nd-1" };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.patch).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }, { id: "ws-2", name: "Globex" }];
    if (url === "/api/workspaces/ws-2/me") return { role_name: "Admin", permissions: ["destinations:read", "destinations:write"], show_locked_actions: false };
    if (url === "/api/workspaces/ws-2/notification-destinations") return [{ ...ops, id: "nd-9", workspace_id: "ws-2", name: "#globex-ops" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/auth/me") return { user: { id: "u-1" } };
    if (url === "/api/workspaces/ws-1/notification-destinations") return [ops];
    if (url === "/api/notification-destinations/nd-1/deliveries") return [];
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("DestinationScreen", () => {
  test("a test the receiver refuses says why", async () => {
    jest.mocked(api.post).mockResolvedValue({ id: "dl-1", destination_id: "nd-1", event: "test", title: "", status: "failed", attempts: 1, http_status: 404, error: "answered 404", created_at: "2026-12-01T10:00:00Z" });
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Send test" }));

    expect(api.post).toHaveBeenCalledWith("/api/notification-destinations/nd-1/test");
    expect(await screen.findByText("Test failed: answered 404")).toBeTruthy();
  });

  test("a refused switch goes back to the saved state and says why", async () => {
    jest.mocked(api.patch).mockRejectedValue(new ApiError(409, { message: "destination nd-1 was deleted" }, "PATCH failed: 409"));
    await renderScreen();

    // The switch is disabled until the viewer's role arrives, and a press before then does nothing.
    await waitFor(() => expect(screen.getByRole("switch", { name: "Send to #ops" })).not.toBeDisabled());
    await act(async () => fireEvent.press(screen.getByRole("switch", { name: "Send to #ops" })));

    expect(api.patch).toHaveBeenCalledWith("/api/notification-destinations/nd-1", { enabled: false });
    expect(await screen.findByText(/was deleted/)).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Send to #ops" })).toBeChecked();
  });

  test("a member who may only read sees the switch disabled and no Send test", async () => {
    me = { role_name: "Developer", permissions: ["destinations:read"], show_locked_actions: false };
    await renderScreen();

    expect(await screen.findByRole("switch", { name: "Send to #ops" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Send test" })).toBeNull();
  });

  test("a notice from a workspace not selected opens its destination, with that workspace's controls", async () => {
    me = { role_name: "Client", permissions: [], show_locked_actions: false };
    mockParams = { id: "nd-9", workspace: "ws-2" };
    await renderScreen();

    expect(await screen.findByText("#globex-ops")).toBeTruthy();
    // The switch asks for that workspace's role only once the destination renders, so it is disabled until that arrives.
    await waitFor(() => expect(screen.getByRole("switch", { name: "Send to #globex-ops" })).not.toBeDisabled());
    expect(await screen.findByRole("button", { name: "Send test" })).toBeTruthy();
  });
});
