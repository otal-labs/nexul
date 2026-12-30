import { QueryClient, QueryClientProvider, notifyManager, onlineManager } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor } from "@testing-library/react-native";
import type { ReactNode } from "react";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { RunDetailsSheet } from "@/components/plays/RunDetailsSheet";
import { RunScreen } from "@/components/plays/RunScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { getTrailKey } from "@/hooks/TrailHooks";
import { queryClient } from "@/lib/queryClient";
import type { Trail } from "@/models/Trail";
import { useRunNoticeStore } from "@/stores/runNoticeStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), patch: jest.fn() } }));
const mockRouter = { push: jest.fn(), replace: jest.fn(), back: jest.fn() };
const mockNavigation = { setParams: jest.fn() };
let mockParams: Record<string, string> = { id: "r-1" };
jest.mock("expo-router", () => ({
  useRouter: () => mockRouter,
  useNavigation: () => mockNavigation,
  useFocusEffect: (effect: () => void) => jest.requireActual<typeof import("react")>("react").useEffect(effect, [effect]),
  useLocalSearchParams: () => mockParams,
}));
jest.mock("react-native-enriched-markdown", () => jest.requireActual("react-native-enriched-markdown/jest"));

// Every step's row reads its words through stepPhrase once per render, so the calls name the steps that were drawn.
const mockStepsDrawn: string[] = [];
jest.mock("@nexul/client-core/agentSteps", () => {
  const actual = jest.requireActual("@nexul/client-core/agentSteps");
  return {
    ...actual,
    stepPhrase: (step: { summary: string }, ...rest: unknown[]) => {
      mockStepsDrawn.push(step.summary);
      return actual.stepPhrase(step, ...rest);
    },
  };
});

notifyManager.setScheduler((callback) => callback());

const question = { request_id: "q", asked_at: "2026-10-01T10:02:00Z", questions: [{ id: "q1", text: "Ship it now?", options: [{ label: "Yes" }, { label: "Not yet" }] }] };

let trail: Trail;
let me: MyWorkspaceInfo;

// The sheet open over the run shares its cache, as on the phone.
const renderRun = async (sheet: ReactNode = null) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <RunScreen tab="board" />
      {sheet}
    </QueryClientProvider>,
  );
  await screen.findAllByText("Fix with AI");
  return client;
};

beforeEach(() => {
  me = { role_name: "Developer", permissions: ["plays:read"], show_locked_actions: false };
  trail = {
    id: "r-1", workspace_id: "ws-1", play_id: "pl-1", play_label: "Fix with AI", target_type: "ticket", target_id: "t-1", project_id: "p-1",
    starter_id: "alice", custom_instructions: "", state: "waiting", started_at: "2026-10-01T10:00:00Z", ended_at: null, last_error: "",
    activity: [{ kind: "question", call_id: "c-q", tool: "AskUserQuestion", summary: "Ship it now?", at: "2026-10-01T10:02:00Z" }],
    question,
  };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.patch).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "alice", login: "alice", name: "Alice" } };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/plays/runs/r-1") return trail;
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("opened by a notice that asks for an answer", () => {
  const open = async (params: Record<string, string>, runs: () => Promise<unknown>, tab: "board" | "more" = "board") => {
    queryClient.clear();
    mockParams = { id: "waiting", ...params };
    jest.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/auth/me") return { user: { id: "alice", login: "alice", name: "Alice" } };
      if (url.startsWith("/api/plays/runs?")) return runs();
      throw new Error(`unexpected GET ${url}`);
    });
    await render(
      <QueryClientProvider client={queryClient}>
        <RunScreen tab={tab} />
      </QueryClientProvider>,
    );
  };
  beforeEach(() => [...Object.values(mockRouter), ...Object.values(mockNavigation)].forEach((mock) => mock.mockClear()));
  afterEach(() => {
    onlineManager.setOnline(true);
    mockParams = { id: "r-1" };
  });

  test("it becomes the viewer's own waiting run, past a teammate's", async () => {
    await open({ type: "ticket", target: "t-1" }, async () => [{ ...trail, id: "r-2", starter_id: "bob" }, trail]);

    await waitFor(() => expect(mockNavigation.setParams).toHaveBeenCalledWith({ id: "r-1" }));
    expect(mockRouter.replace).not.toHaveBeenCalled();
  });

  test.each([
    ["its question was answered", async () => [{ ...trail, question: { ...question, answer: { answers: {} } } }]],
    ["its run ended", async () => [{ ...trail, state: "failed" }]],
    ["only a teammate's run waits", async () => [{ ...trail, starter_id: "bob" }]],
    ["the phone is offline", () => (onlineManager.setOnline(false), Promise.reject(new TypeError("Network request failed")))],
  ])("it gives way to the ticket when %s", async (_case, runs) => {
    await open({ type: "ticket", target: "t-1" }, runs);

    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith("/board/ticket/t-1"));
  });

  test("a stack opens under its own tab, and leaves no run screen behind on this one", async () => {
    await open({ type: "stack", target: "s-1" }, async () => [], "more");

    await waitFor(() => expect(mockRouter.push).toHaveBeenCalledWith("/deploys/stack/s-1", { withAnchor: true }));
    expect(mockRouter.back).toHaveBeenCalledTimes(1);
  });

  test("a viewer who can't read tickets is told there is nothing to answer", async () => {
    await open({ type: "ticket", target: "t-1" }, async () => [], "more");

    expect(await screen.findByText("Nothing to answer")).toBeTruthy();
  });
});

describe("RunScreen", () => {
  test("shows what the server told the starter as the run started, which the run itself never carries", async () => {
    useRunNoticeStore.setState({ notices: { "r-1": "The loop breaker is tripped here" } });
    await renderRun();

    expect(screen.getByRole("alert")).toHaveTextContent("The loop breaker is tripped here");
    useRunNoticeStore.setState({ notices: {} });
  });

  test("a run from an older server, which names no toolset, got every tool and no token of its own", async () => {
    await renderRun(<RunDetailsSheet />);

    expect(screen.getByText("Every tool")).toBeTruthy();
    expect(screen.queryByText(/token of its own/)).toBeNull();
  });

  test("a run whose saved steps hide secrets says how many, and one with none says nothing of masking", async () => {
    trail = { ...trail, masked: 2 };
    const client = await renderRun(<RunDetailsSheet />);

    expect(screen.getByText("2 secrets")).toBeTruthy();
    expect(screen.getByText("Hidden before the steps were saved")).toBeTruthy();

    trail = { ...trail, masked: 0 };
    await act(() => client.invalidateQueries());
    await waitFor(() => expect(screen.queryByText("Masked")).toBeNull());
    expect(screen.queryByText(/hidden before the steps were saved/)).toBeNull();
  });

  test("the tokens show once the run's last frame carries a count, and never without one", async () => {
    trail = { ...trail, state: "running", question: null };
    const client = await renderRun(<RunDetailsSheet />);
    expect(screen.queryByText("Tokens")).toBeNull();

    await act(async () =>
      dispatch(client)({
        topic: "play.run",
        type: "direct",
        payload: { ...trail, trail_id: "r-1", state: "done", activity: null, usage: { input_tokens: 1_200_000, output_tokens: 34_000 } },
      }),
    );
    expect(screen.getByText("1.2M in, 34k out")).toBeTruthy();
  });

  test("a narrowed run names its toolset and that it ran on a token of its own", async () => {
    trail = { ...trail, toolset: "tickets_docs" };
    await renderRun(<RunDetailsSheet />);

    expect(screen.getByText("Tickets and docs")).toBeTruthy();
    expect(screen.getByText("On a token of its own, revoked when the run ends")).toBeTruthy();
  });

  test("says why a run ended, and nothing of a Stop the agent has yet to hear", async () => {
    trail = { ...trail, state: "running", question: null, last_error: "stopped by alice" };
    const client = await renderRun();
    expect(screen.queryByText("stopped by alice")).toBeNull();

    trail = { ...trail, state: "interrupted", ended_at: "2026-10-01T10:05:00Z" };
    await act(() => client.invalidateQueries());
    expect(await screen.findByText("stopped by alice")).toBeTruthy();
  });

  test("lists the values the run was started with", async () => {
    trail = { ...trail, inputs: { environment: "staging", dry_run: "true" } };
    await renderRun(<RunDetailsSheet />);

    expect(screen.getByText("Inputs")).toBeTruthy();
    expect(screen.getByText("environment")).toBeTruthy();
    expect(screen.getByText("staging")).toBeTruthy();
    expect(screen.getByText("dry_run")).toBeTruthy();
  });

  test("someone who neither started the run nor holds plays:write reads its question but can't answer or stop it", async () => {
    trail = { ...trail, starter_id: "bob" };
    await renderRun();

    expect(screen.getByText("Ship it now?", { exact: false })).toBeTruthy();
    expect(screen.getByText("Waiting for the starter's answer")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Send answer" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Stop run" })).toBeNull();
  });

  test("a teammate who may answer picks an option, and types only once the starter lets teammates steer", async () => {
    me = { ...me, permissions: ["plays:read", "plays:write"] };
    trail = { ...trail, starter_id: "bob" };
    const client = await renderRun();
    expect(await screen.findByRole("button", { name: "Yes" })).toBeTruthy();
    expect(screen.queryByLabelText("Something else")).toBeNull();
    expect(screen.getByText("Pick an option. To type an answer of your own, ask whoever started the run to turn on Teammates can steer.")).toBeTruthy();

    trail = { ...trail, teammates_steer: true };
    await act(() => client.setQueryData([getTrailKey, trail.id], trail));
    expect(await screen.findByLabelText("Something else")).toBeTruthy();
  });

  test("its starter answers one question of a few options with one tap, and the run goes on in the same trail", async () => {
    jest.mocked(api.post).mockResolvedValue({ ...trail, state: "running", question: { ...question, answer: { answers: { q1: { selected: ["Yes"] } } } } });
    await renderRun();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Yes" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/plays/runs/r-1/answer", { request_id: "q", answers: { q1: { selected: ["Yes"] } } }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Not yet" })).toBeNull());
  });

  test("its starter answers a question of buttons in their own words", async () => {
    jest.mocked(api.post).mockResolvedValue({ ...trail, state: "running" });
    await renderRun();
    const user = userEvent.setup();

    await user.type(await screen.findByLabelText("Something else"), "Ship it on Monday");
    await user.press(screen.getByRole("button", { name: "Send answer" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/plays/runs/r-1/answer", { request_id: "q", answers: { q1: { text: "Ship it on Monday" } } }));
  });

  test("what was picked for one question is no answer to the next, though both number their questions alike", async () => {
    const options = ["Yes", "No", "Later", "Ask me again"].map((label) => ({ label }));
    trail = { ...trail, question: { ...question, questions: [{ id: "q1", text: "Ship it now?", options }] } };
    const client = await renderRun();
    const user = userEvent.setup();
    await user.press(await screen.findByRole("radio", { name: "Yes" }));

    trail = { ...trail, question: { ...question, request_id: "q-2", questions: [{ id: "q1", text: "Delete the old database?", options }] } };
    await act(() => client.setQueryData([getTrailKey, trail.id], trail));

    expect(await screen.findByText("Delete the old database?", { exact: false })).toBeTruthy();
    expect(screen.getByRole("radio", { name: "Yes" })).not.toBeChecked();
    expect(screen.getByRole("button", { name: "Send answer" })).toBeDisabled();
  });

  test("a teammate gets no steer box until the starter lets teammates steer, then a frame brings it in and Send steers", async () => {
    trail = { ...trail, starter_id: "bob", state: "running", question: null, activity: [] };
    jest.mocked(api.post).mockResolvedValue({ ...trail, teammates_steer: true });
    const client = await renderRun(<RunDetailsSheet />);
    expect(screen.queryByLabelText("Steer this run")).toBeNull();

    await act(async () =>
      dispatch(client)({
        topic: "play.run",
        type: "direct",
        payload: {
          trail_id: "r-1", play_id: "pl-1", target_type: "ticket", target_id: "t-1", state: "running", question: null, ended_at: null, last_error: "",
          activity: null, starter_id: "bob", teammates_steer: true, project_id: "p-1", workspace_id: "ws-1",
        },
      }),
    );
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Steer this run"), "  Keep the old schema.  ");
    await user.press(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/plays/runs/r-1/steer", { message: "Keep the old schema." }));
    expect(await screen.findByText("Sent to the run.")).toBeTruthy();
    expect(screen.queryByRole("switch", { name: "Teammates can steer" })).toBeNull();
  });

  test("a teammate's steer is named above its bubble", async () => {
    trail = {
      ...trail, state: "running", question: null,
      activity: [{ kind: "user_message", call_id: "", tool: "@bob", summary: "Check the migration first.", detail: "Check the migration first.", at: "2026-10-01T10:01:00Z" }],
    };
    await renderRun();

    expect(screen.getByText("@bob")).toBeTruthy();
    expect(screen.getByText("Check the migration first.", { exact: false })).toBeTruthy();
  });

  test("a refused steer says why and keeps the message", async () => {
    trail = { ...trail, state: "running", question: null, activity: [] };
    const refusal = { message: "the run has ended", code: "invalid" };
    jest.mocked(api.post).mockRejectedValue(new ApiError(400, refusal, "POST failed: 400"));
    await renderRun();
    const user = userEvent.setup();

    await user.type(await screen.findByLabelText("Steer this run"), "Stop at the tests.");
    await user.press(screen.getByRole("button", { name: "Send" }));

    expect(await screen.findByText("the run has ended")).toBeTruthy();
    expect(screen.getByLabelText("Steer this run").props.value).toBe("Stop at the tests.");
  });

  test("its starter lets teammates steer even when their role can't write plays", async () => {
    trail = { ...trail, state: "running", question: null, activity: [] };
    jest.mocked(api.patch).mockResolvedValue({ ...trail, teammates_steer: true });
    await renderRun(<RunDetailsSheet />);

    const toggle = await screen.findByRole("switch", { name: "Teammates can steer" });
    expect(toggle).toBeEnabled();
    await act(async () => fireEvent.press(toggle));

    await waitFor(() => expect(api.patch).toHaveBeenCalledWith("/api/plays/runs/r-1", { teammates_steer: true }));
  });

  test("a plays:write holder turns Teammates can steer off on someone else's run, which closes the steer form to them", async () => {
    me = { ...me, permissions: ["plays:read", "plays:write"] };
    trail = { ...trail, starter_id: "bob", state: "running", question: null, activity: [], teammates_steer: true };
    jest.mocked(api.patch).mockResolvedValue({ ...trail, teammates_steer: false });
    await renderRun(<RunDetailsSheet />);

    const toggle = await screen.findByRole("switch", { name: "Teammates can steer" });
    await waitFor(() => expect(toggle).toBeEnabled());
    await act(async () => fireEvent.press(toggle));

    expect(api.patch).toHaveBeenCalledWith("/api/plays/runs/r-1", { teammates_steer: false });
    await waitFor(() => expect(screen.queryByRole("switch", { name: "Teammates can steer" })).toBeNull());
  });

  test("its starter stops it while it runs", async () => {
    trail = { ...trail, state: "running", question: null, activity: [] };
    jest.mocked(api.post).mockResolvedValue({ ...trail, state: "interrupted" });
    await renderRun();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Stop run" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/plays/runs/r-1/stop"));
  });

  test("a step frame lands in the open run without fetching it again", async () => {
    trail = { ...trail, state: "running", question: null, activity: [] };
    const client = await renderRun();
    const getsBefore = jest.mocked(api.get).mock.calls.length;

    await act(async () =>
      dispatch(client)({
        topic: "play.run",
        type: "direct",
        payload: {
          trail_id: "r-1", play_id: "pl-1", target_type: "ticket", target_id: "t-1", state: "running", question: null, ended_at: null, last_error: "",
          activity: { kind: "tool_call", call_id: "c-1", tool: "Bash", summary: "go test ./...", at: "2026-10-01T10:01:00Z" },
          starter_id: "alice", project_id: "p-1", workspace_id: "ws-1",
        },
      }),
    );

    expect(await screen.findAllByText("go test ./...", { exact: false })).not.toHaveLength(0);
    expect(jest.mocked(api.get).mock.calls.slice(getsBefore).map(([url]) => url)).not.toContain("/api/plays/runs/r-1");
  });

  test("an ended run says how long it took and when that was", async () => {
    const ended = Date.now() - 185 * 60_000;
    trail = { ...trail, state: "done", question: null, started_at: new Date(ended - 252_000).toISOString(), ended_at: new Date(ended).toISOString() };
    await renderRun();

    expect(screen.getByText("Done · took 4m 12s · 3h ago")).toBeTruthy();
  });

  test("a step of a long run draws that step and none of the ones before it", async () => {
    const step = (i: number) => ({ kind: "tool_call", call_id: `c-${i}`, tool: i % 2 ? "Bash" : "Read", summary: `step ${i}`, at: `2026-10-01T10:${String(i).padStart(2, "0")}:00Z` });
    trail = { ...trail, state: "running", question: null, activity: Array.from({ length: 40 }, (_, i) => step(i)) as Trail["activity"] };
    const client = await renderRun();
    expect(await screen.findAllByText(/step 0/)).not.toHaveLength(0);
    mockStepsDrawn.length = 0;

    await act(async () =>
      dispatch(client)({
        topic: "play.run",
        type: "direct",
        payload: {
          trail_id: "r-1", play_id: "pl-1", target_type: "ticket", target_id: "t-1", state: "running", question: null, ended_at: null, last_error: "",
          activity: step(40), starter_id: "alice", project_id: "p-1", workspace_id: "ws-1",
        },
      }),
    );

    expect([...new Set(mockStepsDrawn)]).toEqual(["step 40"]);
  });
});
