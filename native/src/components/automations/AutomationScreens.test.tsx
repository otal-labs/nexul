import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { AutomationRun } from "@nexul/client-core/automationRun";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { AutomationRunScreen } from "@/components/automations/AutomationRunScreen";
import { AutomationsScreen } from "@/components/automations/AutomationsScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
const mockPush = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ push: mockPush }),
  useLocalSearchParams: () => ({ id: "auto-1", runId: "run-2" }),
  Stack: { Screen: () => null },
}));

const run: AutomationRun = {
  id: "run-2", automation_id: "auto-1", event_topic: "ticket.finished", event_id: "ev-1", outcome: "failure", error: "Slack answered 500",
  started_at: "2026-12-21T10:00:00Z", finished_at: "2026-12-21T10:00:03Z", duration_ms: 3000, logs: "", created_at: "2026-12-21T10:00:00Z",
  steps: [
    { name: "load-ticket", run_id: "run-1", status: "done", attempts: 1, started_at: "2026-12-21T09:00:00.000Z", finished_at: "2026-12-21T09:00:00.400Z" },
    { name: "post-to-slack", run_id: "run-2", status: "failed", error: "Slack answered 500", attempts: 3, started_at: "2026-12-21T10:00:00.000Z", finished_at: "2026-12-21T10:00:01.200Z" },
  ],
};

const renderWith = (ui: React.ReactElement) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

beforeEach(() => {
  mockPush.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockReset();
});

describe("AutomationRunScreen", () => {
  test("a run that's gone, or not the viewer's to read, says so", async () => {
    jest.mocked(api.get).mockRejectedValue(new ApiError(404, { message: "not found" }, "GET failed: 404"));
    await renderWith(<AutomationRunScreen />);
    expect(await screen.findByText("This run is gone, or you can't see it.")).toBeTruthy();
  });

  test("lists the event's durable steps: a failed one with its error and tries, and one an earlier delivery finished", async () => {
    jest.mocked(api.get).mockResolvedValue(run);
    await renderWith(<AutomationRunScreen />);

    expect(await screen.findByLabelText("post-to-slack, Failed, Slack answered 500, 3 tries · 1.2s")).toBeTruthy();
    expect(screen.getByLabelText("load-ticket, Done, 400ms, Kept from an earlier run")).toBeTruthy();
    expect(screen.getAllByText("Kept from an earlier run")).toHaveLength(1);
    expect(api.get).toHaveBeenCalledWith("/api/automations/auto-1/runs/run-2");
  });

  test("names who ran one by hand and the values they gave", async () => {
    const { steps: _steps, ...rest } = run;
    jest.mocked(api.get).mockImplementation(async (path: string) => {
      if (path === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
      if (path.endsWith("/people")) return { people: [{ user_id: "u-1", login: "alice", display_name: "Alice", avatar_url: "" }] };
      return { ...rest, event_topic: "manual", started_by: "u-1", inputs: { pr: "https://example.com/1", notify: false } };
    });
    await renderWith(<AutomationRunScreen />);

    expect(await screen.findByText("Alice")).toBeTruthy();
    expect(screen.getByText("Run by hand")).toBeTruthy();
    expect(screen.getByText("https://example.com/1")).toBeTruthy();
    expect(screen.getByText("false")).toBeTruthy();
  });
});

describe("AutomationsScreen", () => {
  test("a list the viewer may not read says so", async () => {
    jest.mocked(api.get).mockImplementation(async (path: string) => {
      if (path === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
      throw new ApiError(403, { message: "You need automations:read" }, "GET failed: 403");
    });
    await renderWith(<AutomationsScreen />);
    expect(await screen.findByText("You can't see this workspace's automations.")).toBeTruthy();
  });

  test("names each automation's state and trigger, and opens it", async () => {
    jest.mocked(api.get).mockImplementation(async (path: string) => {
      if (path === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
      if (path === "/api/automations?workspace_id=ws-1") {
        return [
          { id: "auto-1", workspace_id: "ws-1", name: "Ticket finished", description: "", kind: "default", enabled: false, subscriptions: ["ticket.finished"] },
          { id: "auto-2", workspace_id: "ws-1", name: "Nightly", description: "", kind: "custom", enabled: true, creator_inactive: true, subscriptions: ["ticket.finished"] },
        ];
      }
      throw new Error(`unexpected GET ${path}`);
    });
    await renderWith(<AutomationsScreen />);

    expect(await screen.findByRole("button", { name: "Nightly, Stopped: creator's account not active, ticket.finished" })).toBeTruthy();
    await userEvent.setup().press(await screen.findByRole("button", { name: "Ticket finished, Off, ticket.finished" }));

    expect(mockPush).toHaveBeenCalledWith("/more/automations/auto-1");
  });
});
