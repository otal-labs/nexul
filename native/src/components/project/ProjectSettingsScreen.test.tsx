import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { Linking } from "react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";
import type { ProjectMailAddress } from "@nexul/client-core/projectMail";
import type { StatusPageView } from "@nexul/client-core/statusPage";

import { api } from "@/api/client";
import { ProjectSettingsScreen } from "@/components/project/ProjectSettingsScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));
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
let mail: ProjectMailAddress;
let client: QueryClient;

const reads = (path: string) => jest.mocked(api.get).mock.calls.filter(([url]) => url.endsWith(path)).length;
const statusReads = () => reads("/status-page");
const mailReads = () => reads("/mail-address");
const mirrorReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url.startsWith("/api/docs/mirror")).length;

const renderScreen = async () => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url === "/api/workspaces/ws-1/me") return Promise.resolve(me);
    if (url.startsWith("/api/projects?")) return Promise.resolve([project]);
    if (url === "/api/projects/p-1") return Promise.resolve(project);
    if (url === "/api/projects/p-1/status-page") return Promise.resolve(view);
    if (url === "/api/projects/p-1/mail-address") return Promise.resolve(mail);
    if (url === "/api/projects/p-1/secret-scans") return Promise.resolve([{ project_id: "p-1", owner: "acme", repo: "api", enabled: true, skipped: 0, open: 2 }]);
    if (url === "/api/docs/mirror?project_id=p-1") return Promise.resolve({ mirror: null });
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
  jest.mocked(api.put).mockReset();
  mail = { enabled: true, address: "tickets+abc123@example.com", inbound_on: true, dropped_last_hour: 0 };
  me = { role_name: "Owner", permissions: ["stacks:read"], show_locked_actions: false };
  view = publicPage("Outage");
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("ProjectSettingsScreen", () => {
  test("a viewer who can't read the project's stacks never asks for its status page", async () => {
    me = { role_name: "Member", permissions: ["tickets:read"], show_locked_actions: false };
    await renderScreen();

    expect(await screen.findByText("Releases")).toBeTruthy();
    expect(screen.queryByText("Status page")).toBeNull();
    expect(statusReads()).toBe(0);
    expect(mailReads()).toBe(0);
  });

  test("a viewer who can read the project but not its repositories never asks for their scans", async () => {
    me = { role_name: "Member", permissions: ["projects:read"], show_locked_actions: false };
    await renderScreen();

    expect(await screen.findByText("Repositories")).toBeTruthy();
    expect(reads("/secret-scans")).toBe(0);
    expect(screen.queryByText("2 open")).toBeNull();

    me = { role_name: "Member", permissions: ["projects:read", "repositories:read"], show_locked_actions: false };
    await act(async () => client.invalidateQueries());
    expect(await screen.findByText("2 open")).toBeTruthy();
  });

  test("docs in git follows docs:read alone: a viewer who reads every other area never asks for the mirror", async () => {
    me = { role_name: "Member", permissions: ["tickets:read", "stacks:read", "projects:read", "plays:read", "deploys:read"], show_locked_actions: false };
    await renderScreen();
    expect(await screen.findByText("Releases")).toBeTruthy();
    await act(async () => {});
    expect(screen.queryByText("Docs in git")).toBeNull();
    expect(mirrorReads()).toBe(0);

    me = { role_name: "Member", permissions: ["docs:read"], show_locked_actions: false };
    await renderScreen();
    expect(await screen.findByText("Docs in git")).toBeTruthy();
    expect(mirrorReads()).toBeGreaterThan(0);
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

  test("a refused turn-off keeps the address on screen and says why", async () => {
    me = { role_name: "Member", permissions: ["projects:write"], show_locked_actions: false };
    jest.mocked(api.put).mockRejectedValue(new Error("You can't change this project."));
    await renderScreen();

    await act(async () => fireEvent.press(await screen.findByRole("button", { name: "Turn off" })));
    expect(await screen.findByText("You can't change this project.")).toBeTruthy();
    expect(screen.getByText("tickets+abc123@example.com")).toBeTruthy();
  });

  test("turning the address off takes it off the screen, and on again shows the new one", async () => {
    me = { role_name: "Member", permissions: ["projects:write"], show_locked_actions: false };
    await renderScreen();
    expect(await screen.findByText("tickets+abc123@example.com")).toBeTruthy();

    jest.mocked(api.put).mockResolvedValueOnce({ enabled: false, inbound_on: true, dropped_last_hour: 0 });
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Turn off" })));
    expect(api.put).toHaveBeenLastCalledWith("/api/projects/p-1/mail-address", { enabled: false });
    expect(await screen.findByText("Off")).toBeTruthy();
    expect(screen.queryByText("tickets+abc123@example.com")).toBeNull();

    jest.mocked(api.put).mockResolvedValueOnce({ enabled: true, address: "tickets+def456@example.com", inbound_on: true, dropped_last_hour: 0 });
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Turn on" })));
    expect(await screen.findByText("tickets+def456@example.com")).toBeTruthy();
  });
});
