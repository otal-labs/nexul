import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { Linking } from "react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ProjectSettingsScreen } from "@/components/project/ProjectSettingsScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import type { StatusPageView } from "@/models/StatusPage";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn() }));
jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
  useLocalSearchParams: () => ({ id: "p-1" }),
}));

const project = { id: "p-1", name: "Acme Shop", prefix: "ACME" };
const incident = { id: "o-1", stack_id: "s-1", name: "API", state: "down" as const, started_at: "2026-12-19T10:00:00Z", summary: "Outage", written: false };
const publicPage = (summary: string): StatusPageView => ({
  page: { project_id: "p-1", public: true, url: "https://example.com/pub/status/abc", title: "Acme", stacks: [{ stack_id: "s-1", name: "API" }], updated_at: "" },
  incidents: [{ ...incident, summary }],
});

let me: MyWorkspaceInfo;
let view: StatusPageView;
let client: QueryClient;

const statusReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url.endsWith("/status-page")).length;

const renderScreen = async () => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url === "/api/workspaces/ws-1/me") return Promise.resolve(me);
    if (url.startsWith("/api/projects?")) return Promise.resolve([project]);
    if (url === "/api/projects/p-1") return Promise.resolve(project);
    if (url === "/api/projects/p-1/status-page") return Promise.resolve(view);
    return Promise.reject(new Error(`unexpected ${url}`));
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <ProjectSettingsScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  jest.spyOn(Linking, "openURL").mockResolvedValue(true);
  jest.mocked(api.get).mockReset();
  me = { role_name: "Owner", permissions: ["stacks:read"], show_locked_actions: false };
  view = publicPage("Outage");
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("ProjectSettingsScreen", () => {
  test("a viewer who can't read the project's stacks never asks for its status page", async () => {
    me = { role_name: "Member", permissions: ["tickets:read"], show_locked_actions: false };
    await renderScreen();

    expect(await screen.findByText("Nothing here you can read in this project.")).toBeTruthy();
    expect(screen.queryByText("Status page")).toBeNull();
    expect(statusReads()).toBe(0);
  });

  test("a page that is off shows no address to open or copy", async () => {
    view = { page: { project_id: "p-1", public: false, title: "Acme", stacks: [{ stack_id: "s-1", name: "API" }], updated_at: "" }, incidents: [] };
    await renderScreen();

    expect(await screen.findByText("Off")).toBeTruthy();
    expect(screen.queryByText("Address")).toBeNull();
    expect(screen.queryByRole("button", { name: "Copy" })).toBeNull();
    expect(screen.getByText("No incidents in the last 30 days.")).toBeTruthy();
  });

  test("an address sent as a bare path, before the instance has one, opens on the phone's own host", async () => {
    useSessionStore.setState({ host: "https://nexul.example.com" });
    view = { ...publicPage("Outage"), page: { ...publicPage("Outage").page!, url: "/pub/status/abc" } };
    await renderScreen();

    expect(await screen.findByText("https://nexul.example.com/pub/status/abc")).toBeTruthy();
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Open" })));
    expect(Linking.openURL).toHaveBeenCalledWith("https://nexul.example.com/pub/status/abc");
  });

  test("a status page frame refreshes only the project it names", async () => {
    await renderScreen();
    expect(await screen.findByText("https://example.com/pub/status/abc")).toBeTruthy();
    const before = statusReads();

    view = publicPage("Back soon");
    const frame = (projectId: string) => ({ topic: "stack.status_page_changed", type: "event", payload: { project_id: projectId, workspace_id: "ws-1", public: true, actor_id: "u-1" } });
    await act(async () => dispatch(client)(frame("p-2")));
    expect(statusReads()).toBe(before);

    await act(async () => dispatch(client)(frame("p-1")));
    expect(await screen.findByText("Back soon")).toBeTruthy();
  });
});
