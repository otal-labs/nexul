import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";
import { AppState } from "react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";
import type { PlayInput } from "@nexul/client-core/plays";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { RunPlaySheet } from "@/components/plays/RunPlaySheet";
import { dropAnswers, keepAnswers, keepAnswersOf } from "@/lib/keptAnswers";
import { emptyPhone } from "@/lib/sqliteFake";
import { useRunNoticeStore } from "@/stores/runNoticeStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-sqlite", () => jest.requireActual<typeof import("@/lib/sqliteFake")>("@/lib/sqliteFake").sqliteFake);
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockRouter = { back: jest.fn(), push: jest.fn() };
const ticketParams = { playId: "pl-1", label: "Fix with AI", targetType: "ticket", targetId: "t-1", projectId: "p-1", stage: "progress" };
const mockParams: { current: Record<string, string> } = { current: ticketParams };
jest.mock("expo-router", () => ({
  useRouter: () => mockRouter,
  useLocalSearchParams: () => mockParams.current,
}));

let me: MyWorkspaceInfo;
let inputs: PlayInput[] | undefined;

const renderSheet = (client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) => {
  return render(
    <QueryClientProvider client={client}>
      <RunPlaySheet />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  mockParams.current = ticketParams;
  me = { role_name: "Developer", permissions: ["plays:run"], show_locked_actions: false };
  inputs = undefined;
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockRouter.back.mockReset();
  mockRouter.push.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/workspaces/ws-1/plays/applicable?project_id=p-1&type=ticket&stage=progress") {
      return [{ id: "pl-1", label: "Fix with AI", type: "ticket", can_run: true, ...(inputs && { inputs }) }];
    }
    if (url === "/api/workspaces/ws-1/plays/applicable?project_id=p-1&type=stack") return [{ id: "pl-9", label: "Investigate a crash", type: "stack", can_run: true }];
    throw new Error(`unexpected GET ${url}`);
  });
});

afterEach(() => {
  keepAnswersOf(null);
  dropAnswers(new QueryClient());
});
afterAll(emptyPhone);

describe("RunPlaySheet", () => {
  test("a run no computer of the person's can take shows why and that the web picks where, and stays open", async () => {
    const refusal = { message: "None of your computers has this project.", code: "invalid", details: { reason: "needs_location" } };
    jest.mocked(api.post).mockRejectedValue(new ApiError(400, refusal, "POST failed: 400"));
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Run" }));

    expect(await screen.findByText("None of your computers has this project.")).toBeTruthy();
    expect(screen.getByText(/Pick the computer on the web once/)).toBeTruthy();
    expect(mockRouter.back).not.toHaveBeenCalled();
  });

  test("a run started past a tripped loop breaker keeps the server's notice for its run screen", async () => {
    const notice = "Fix with AI's loop breaker is tripped on this ticket; automatic runs wait for a reset";
    jest.mocked(api.post).mockResolvedValue({ id: "r-7", target_type: "ticket", target_id: "t-1", notice });
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Run" }));

    await waitFor(() => expect(mockRouter.push).toHaveBeenCalledWith("/board/run/r-7", { withAnchor: true }));
    expect(useRunNoticeStore.getState().notices["r-7"]).toBe(notice);
  });

  test("starts the play on the ticket with this run's instructions, then opens the run", async () => {
    jest.mocked(api.post).mockResolvedValue({ id: "r-9", target_type: "ticket", target_id: "t-1" });
    await renderSheet();
    const user = userEvent.setup();

    await user.type(await screen.findByLabelText("Instructions for this run"), "  Docs only.  ");
    await user.press(screen.getByRole("button", { name: "Run" }));

    await waitFor(() => expect(mockRouter.push).toHaveBeenCalledWith("/board/run/r-9", { withAnchor: true }));
    expect(api.post).toHaveBeenCalledWith("/api/plays/pl-1/run", {
      target_type: "ticket",
      target_id: "t-1",
      custom_instructions: "Docs only.",
      memory_ids: [],
      model_options: [],
    });
    expect(mockRouter.back).toHaveBeenCalled();
  });

  test("a required input without a default holds Run, and the run carries every input with its default", async () => {
    inputs = [
      { name: "branch", type: "text", required: true },
      { name: "environment", type: "choice", options: ["staging", "production"], default: "staging" },
      { name: "dry_run", type: "boolean" },
    ];
    jest.mocked(api.post).mockResolvedValue({ id: "r-9", target_type: "ticket", target_id: "t-1" });
    await renderSheet();
    const user = userEvent.setup();

    expect(await screen.findByText("Fill in branch to run.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Run" })).toBeDisabled();
    expect(screen.getByRole("radio", { name: "staging" })).toBeChecked();

    await user.type(screen.getByLabelText("branch"), "fix/login");
    await user.press(screen.getByRole("radio", { name: "production" }));
    await user.press(screen.getByRole("button", { name: "Run" }));

    await waitFor(() =>
      expect(api.post).toHaveBeenCalledWith("/api/plays/pl-1/run", {
        target_type: "ticket",
        target_id: "t-1",
        custom_instructions: "",
        inputs: { branch: "fix/login", environment: "production", dry_run: "false" },
        memory_ids: [],
        model_options: [],
      }),
    );
  });

  test("a sheet opened on inputs kept from an earlier launch holds Run until their defaults are in", async () => {
    inputs = [{ name: "environment", type: "choice", options: ["staging", "production"], default: "staging" }];
    keepAnswersOf({ host: "https://nexul.example.com", token: "ses_alice" });
    const start = () => {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      keepAnswers(client);
      return client;
    };
    const first = await renderSheet(start());
    expect(await screen.findByRole("radio", { name: "staging" })).toBeChecked();
    jest.mocked(AppState.addEventListener).mock.calls.forEach(([, change]) => change("background"));
    await first.unmount();
    const answers = jest.mocked(api.get).getMockImplementation();
    let answer: () => void = () => undefined;
    const online = new Promise<void>((resolve) => (answer = resolve));
    jest.mocked(api.get).mockImplementation((path) => online.then(() => answers?.(path)));

    await renderSheet(start());
    expect(screen.getByRole("radio", { name: "staging" })).not.toBeChecked();
    expect(screen.getByRole("button", { name: "Run" })).toBeDisabled();

    await act(async () => answer());
    expect(await screen.findByRole("radio", { name: "staging" })).toBeChecked();
    expect(screen.getByRole("button", { name: "Run" })).toBeEnabled();
  });

  test("a plays list that fails to load says so above the sheet's fields", async () => {
    jest.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
      if (url === "/api/workspaces/ws-1/me") return me;
      throw new Error("The plays didn't load.");
    });
    await renderSheet();

    expect(await screen.findByText("The plays didn't load.")).toBeTruthy();
  });

  test("a viewer whose role can't run plays gets no Run", async () => {
    me = { role_name: "Client", permissions: [], show_locked_actions: false };
    await renderSheet();

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    expect(screen.queryByRole("button", { name: "Run" })).toBeNull();
  });

  test("a Diagnose run on a stack names the deploy it looks into", async () => {
    mockParams.current = { playId: "pl-9", label: "Investigate a crash", targetType: "stack", targetId: "s-1", projectId: "p-1", stage: "", deployId: "d-1" };
    jest.mocked(api.post).mockResolvedValue({ id: "r-7", target_type: "stack", target_id: "s-1" });
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Run" }));

    await waitFor(() => expect(mockRouter.push).toHaveBeenCalledWith("/more/runs/r-7", { withAnchor: true }));
    expect(api.post).toHaveBeenCalledWith("/api/plays/pl-9/run", expect.objectContaining({ target_type: "stack", target_id: "s-1", deploy_id: "d-1" }));
  });
});
