import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderRouter, screen, waitFor } from "expo-router/testing-library";

import { api } from "@/api/client";
import { MoreScreen } from "@/components/settings/MoreScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });

const renderMore = () =>
  renderRouter(
    {
      "(tabs)/more/index": () => (
        <QueryClientProvider client={client}>
          <MoreScreen />
        </QueryClientProvider>
      ),
    },
    { initialUrl: "/more" },
  );

const serve = (runners: unknown[], me: object) =>
  jest.mocked(api.get).mockImplementation(async (path: string) => {
    if (path === "/api/runners") return runners;
    if (path === "/api/auth/me") return { user: { id: "u-1" }, ...me };
    return [];
  });

describe("MoreScreen", () => {
  beforeEach(() => client.clear());

  test.each([
    { who: "a Client who sees no runner and can't add a machine", runners: [], me: { instance_permissions: [] }, row: false },
    { who: "someone who sees a runner", runners: [{ id: "r-1" }], me: { instance_permissions: [] }, row: true },
    { who: "someone who can add machines", runners: [], me: { instance_permissions: ["machines:create"] }, row: true },
  ])("Runners row for $who: $row", async ({ runners, me, row }) => {
    serve(runners, me);
    await renderMore();

    expect(await screen.findByText("Docs")).toBeTruthy();
    await waitFor(() => expect(client.getQueryState(["getRunners"])?.status).toBe("success"));
    await waitFor(() => expect(client.getQueryState(["getMe"])?.status).toBe("success"));
    await waitFor(() => expect(screen.queryByText("Runners") !== null).toBe(row));
  });

  test.each([
    { who: "the workspace Owner", isOwner: true },
    { who: "a member who is not the Owner", isOwner: false },
  ])("Import row for $who: $isOwner", async ({ isOwner }) => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    jest.mocked(api.get).mockImplementation(async (path: string) => {
      if (path === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
      if (path === "/api/workspaces/ws-1/me") return { role_name: "R", permissions: [], roles: [{ id: "r-1", name: "R", is_owner: isOwner }] };
      if (path === "/api/auth/me") return { user: { id: "u-1" }, instance_permissions: [] };
      return [];
    });
    await renderMore();

    expect(await screen.findByText("Docs")).toBeTruthy();
    await waitFor(() => expect(client.getQueryState(["getMyRole", "ws-1"])?.status).toBe("success"));
    await waitFor(() => expect(screen.queryByText("Import") !== null).toBe(isOwner));
  });

  test.each([
    { who: "someone who can't read every account", me: { instance_permissions: ["machines:create"] }, row: false },
    { who: "an accounts:read holder", me: { instance_permissions: ["accounts:read"] }, row: true },
  ])("Access review row for $who: $row", async ({ me, row }) => {
    serve([], me);
    await renderMore();

    expect(await screen.findByText("Docs")).toBeTruthy();
    await waitFor(() => expect(client.getQueryState(["getMe"])?.status).toBe("success"));
    await waitFor(() => expect(screen.queryByText("Access review") !== null).toBe(row));
  });
});
