import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import type { InterviewAnswer } from "@/models/InterviewAnswer";
import type { InterviewQuestion } from "@/models/InterviewTemplate";
import type { Memory } from "@/models/Memory";
import type { ListedPlay } from "@/models/Play";
import type { Trail } from "@/models/Trail";
import { InterviewPage } from "@/pages/InterviewPage";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { emptyDocJson } from "@/utils/emptyDocJson";
import { renderWithClient, testClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
const perms = vi.hoisted(() => ({ denied: [] as string[] }));
vi.mock("@/hooks/WorkspaceHooks", () => ({
  useHasPermission: (value: string) => !perms.denied.includes(value),
  useSelectedWorkspace: () => undefined,
}));
vi.mock("@/hooks/useActionState", () => {
  const state = ({ permission }: { permission: string }) => ({ state: perms.denied.includes(permission) ? "hidden" : "live" });
  return { useActionState: state, useActionStates: (gates: { permission: string }[]) => gates.map(state) };
});
const access = vi.hoisted(() => ({ areas: ["tickets"] as string[] }));
vi.mock("@/hooks/AccessHooks", () => ({ useAreaAccess: () => (area: string) => access.areas.includes(area) }));
vi.mock("@/components/doc/DocBodyView", () => ({ DocBodyView: ({ body }: { body: string }) => <div>{body}</div> }));

const project = { id: "p-1", name: "Backend", prefix: "BE", position: 0, created_at: "", updated_at: "" };

const interview: Memory = {
  id: "mem-i",
  workspace_id: "ws-1",
  project_id: "p-1",
  kind: "interview",
  title: "Interview",
  when_to_use: "",
  body: "## Stack",
  always_included: true,
  footer: false,
  version: 1,
  created_by: "u-1",
  created_at: "",
  updated_by: "u-1",
  updated_at: "",
  last_read_at: null,
  state: "published",
  unpublished_changes: false,
  published_version: 1,
};

const renderPage = (entry = "/acme/projects/BE/interview", client = testClient()) =>
  renderWithClient(
    <MemoryRouter initialEntries={[entry]}>
      <Routes>
        <Route path="/acme/projects/:projectId/interview/:tab?" element={<InterviewPage />} />
      </Routes>
    </MemoryRouter>,
    client,
  );

const interviewPlay: ListedPlay = {
  id: "play-interview",
  workspace_id: "ws-1",
  label: "Interview",
  type: "interview",
  description: "Asks one question at a time.",
  instructions: "",
  enabled: true,
  show_when_stage: null,
  excluded_project_ids: [],
  repository: "app",
  builtin_key: "",
  created_by: "",
  created_at: "",
  updated_at: "",
  can_run: true,
};

const organised: InterviewQuestion = {
  text: "How is the code organised?",
  hint: "",
  multi_select: false,
  options: [
    { label: "Layers", description: "" },
    { label: "Feature folders", description: "" },
  ],
};
const testing: InterviewQuestion = { text: "When are tests written?", hint: "", multi_select: false, options: [] };
const vocabulary: InterviewQuestion = { text: "Which words mean something here?", hint: "", multi_select: false, options: [] };

const stored = (round: number, question: string, patch: Partial<InterviewAnswer> = {}): InterviewAnswer => ({
  id: `a-${round}-${question}`,
  workspace_id: "ws-1",
  project_id: "p-1",
  round,
  question,
  selected: [],
  text: "With the change",
  skipped: false,
  answered_by: "u-1",
  answered_at: "",
  ...patch,
});

interface Setup {
  memories?: Memory[];
  questions?: InterviewQuestion[];
  answers?: InterviewAnswer[];
  plays?: ListedPlay[];
  trails?: () => Trail[];
}

const mockApi = ({ memories = [], questions = [organised, testing], answers = [], plays = [], trails = () => [] }: Setup = {}) =>
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/projects") return { data: [project] };
    if (url === "/api/auth/me") return { data: { user: { id: "u-1" } } };
    if (url === "/api/plays/runs") return { data: trails() };
    if (url === "/api/memories") return { data: memories };
    if (url === "/api/memories/interview-template") return { data: { questions } };
    if (url === "/api/memories/interview-answers") return { data: answers };
    if (url === "/api/workspaces/ws-1/plays/applicable") return { data: plays };
    if (url === "/api/pairing/resolve") return { data: { ok: true, computer_id: "c-1" } };
    if (url === "/api/pairing/presence") return { data: { computers: { "c-1": "connected" } } };
    return { data: [] };
  });

const waitingTrail = (patch: Partial<Trail> = {}): Trail => ({
  id: "tr-1", workspace_id: "ws-1", play_id: "play-interview", play_label: "Interview", target_type: "interview", target_id: "p-1",
  project_id: "p-1", conversation_id: "c-1", starter_id: "u-1", via: "web", selected_memory_ids: [], custom_instructions: "",
  computer_id: "", provider: "", model: "", harness_session_id: "", state: "waiting", started_at: "", ended_at: null, last_error: "",
  failure_reason: "", reply_message_id: "", activity: [],
  question: {
    request_id: "req-1",
    asked_at: "",
    questions: [
      {
        id: "runner",
        text: "Which test runner? ci.yml runs both bun test and vitest.",
        header: "Tests",
        options: [{ label: "Vitest (Recommended)", value: "vitest" }, { label: "Bun" }],
      },
      { id: "floor", text: "What coverage floor?", header: "Coverage", options: [] },
    ],
  },
  ...patch,
});

const section = (name: RegExp) => screen.findByRole("button", { name });

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.put).mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  access.areas = ["tickets"];
  perms.denied = [];
});

describe("InterviewPage", () => {
  it("says so when the project does not exist", async () => {
    mockApi();
    renderPage("/acme/projects/NOPE/interview");
    expect(await screen.findByText("Project not found")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to your board" })).toHaveAttribute("href", "/acme/board");
  });

  it("does not send a viewer who can't read tickets to the board from a missing project", async () => {
    access.areas = [];
    mockApi();
    renderPage("/acme/projects/NOPE/interview");
    expect(await screen.findByText("Project not found")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Go to your board" })).not.toBeInTheDocument();
  });

  it("opens the first question neither answered nor skipped and counts the rest", async () => {
    mockApi({
      questions: [organised, testing, vocabulary],
      answers: [stored(0, organised.text, { text: "", selected: ["Layers"] }), stored(0, testing.text, { skipped: true, text: "" })],
    });
    renderPage();

    expect(await section(/Which words mean something here\?/)).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: /How is the code organised\?/ })).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByText("Layers")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Initial questions/ })).toHaveTextContent("1/3");
    // Asked by project, so a member in it can read the questions.
    expect(api.get).toHaveBeenCalledWith("/api/memories/interview-template", { params: { project_id: "p-1" } });
  });

  it("saves the answer on Next and opens the next question", async () => {
    mockApi();
    vi.mocked(api.put).mockResolvedValue({ data: stored(0, organised.text, { text: "", selected: ["Layers"] }) });
    const user = userEvent.setup();
    renderPage();

    await user.click(await screen.findByRole("radio", { name: "Layers" }));
    await user.click(screen.getByRole("button", { name: "Next" }));

    expect(api.put).toHaveBeenCalledWith("/api/memories/interview-answers", {
      project_id: "p-1",
      round: 0,
      question: organised.text,
      selected: ["Layers"],
      text: "",
    });
    expect(await section(/When are tests written\?/)).toHaveAttribute("aria-expanded", "true");
  });

  it("saves a skip through the skip route", async () => {
    mockApi();
    vi.mocked(api.post).mockResolvedValue({ data: stored(0, organised.text, { skipped: true, text: "" }) });
    const user = userEvent.setup();
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Skip" }));

    expect(api.post).toHaveBeenCalledWith("/api/memories/interview-answers/skip", {
      project_id: "p-1",
      round: 0,
      question: organised.text,
      selected: [],
      text: "",
    });
  });

  it("folds the initial questions once the agent has asked a round of follow-ups", async () => {
    mockApi({
      answers: [
        stored(0, organised.text),
        stored(0, testing.text),
        stored(1, "Where do fixtures live?", { why: "The checkout has two folders.", text: "" }),
      ],
    });
    renderPage();

    expect(await section(/Initial questions/)).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("button", { name: /Follow-ups, round 1/ })).toHaveTextContent("0/1");
    expect(screen.getByText("The checkout has two folders.")).toBeInTheDocument();
  });

  it("offers Done to start the run once every initial question is answered or skipped", async () => {
    mockApi({ answers: [stored(0, organised.text), stored(0, testing.text, { skipped: true, text: "" })], plays: [interviewPlay] });
    renderPage();
    expect(await screen.findByRole("button", { name: /Done/ })).toBeInTheDocument();
  });

  it("never offers the drafting play as the interview's run", async () => {
    const draftPlay: ListedPlay = { ...interviewPlay, id: "play-draft", label: "Draft interview", description: "Drafts answers.", builtin_key: "interview-draft" };
    mockApi({ answers: [stored(0, organised.text), stored(0, testing.text, { skipped: true, text: "" })], plays: [draftPlay, interviewPlay] });
    renderPage();
    expect(await screen.findByRole("button", { name: /Done/ })).toHaveAttribute("title", interviewPlay.description);
  });

  it("shows the answers read-only to someone who may not answer", async () => {
    perms.denied = ["memories:write"];
    mockApi({ answers: [stored(0, organised.text)] });
    renderPage();

    expect(await screen.findByText("With the change")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /How is the code organised\?/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Next" })).not.toBeInTheDocument();
  });

  it("keeps Regenerate above the questions and shows an existing memory on its own tab", async () => {
    const user = userEvent.setup();
    mockApi({ memories: [interview], plays: [interviewPlay] });
    renderPage();

    expect(await screen.findByText("An earlier interview wrote this memory. Answer these and the agent updates it.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Initial questions/ })).toHaveTextContent("0/2");
    expect(await screen.findByRole("button", { name: /Regenerate/ })).toBeInTheDocument();
    expect(screen.queryByText("## Stack")).not.toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Memory" }));
    expect(await screen.findByText("## Stack")).toBeInTheDocument();
  });

  it("holds the run line and tabs under one loader until readiness is in, so the readiness note never lands above them", async () => {
    let answerReadiness = () => {};
    const readiness = new Promise<void>((resolve) => (answerReadiness = resolve));
    const rest = mockApi({ plays: [interviewPlay] }).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (url: string, config?: object) => {
      if (url === "/api/pairing/resolve") await readiness;
      return rest(url, config);
    });
    renderPage();

    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/pairing/resolve", expect.anything()));
    expect(await screen.findByRole("status")).toBeInTheDocument();
    expect(screen.queryByText("Not generated yet")).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Questions" })).not.toBeInTheDocument();

    answerReadiness();
    expect(await screen.findByText("Not generated yet")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Questions" })).toBeInTheDocument();
  });

  it("offers Audit via AI only once the memory exists", async () => {
    const auditPlay: ListedPlay = { ...interviewPlay, id: "play-audit", label: "Audit via AI", description: "Audits the code.", builtin_key: "audit" };
    mockApi({ answers: [stored(0, organised.text), stored(0, testing.text)], plays: [auditPlay, interviewPlay] });
    const { unmount } = renderPage();
    expect(await screen.findByRole("button", { name: /Done/ })).toHaveAttribute("title", interviewPlay.description);
    expect(screen.queryByRole("button", { name: /Audit via AI/ })).not.toBeInTheDocument();
    unmount();

    mockApi({ memories: [interview], plays: [auditPlay, interviewPlay] });
    renderPage();
    expect(await screen.findByRole("button", { name: /Audit via AI/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Regenerate$/ })).toBeInTheDocument();
  });

  it("treats the empty memory a drafting run creates as no memory yet", async () => {
    const auditPlay: ListedPlay = { ...interviewPlay, id: "play-audit", label: "Audit via AI", description: "Audits the code.", builtin_key: "audit" };
    mockApi({ memories: [{ ...interview, body: emptyDocJson }], plays: [auditPlay, interviewPlay] });
    renderPage("/acme/projects/BE/interview/memory");

    expect(await screen.findByText("No memory yet")).toBeInTheDocument();
    expect(screen.getByText("Not generated yet")).toBeInTheDocument();
    expect(screen.queryByText(/came from an earlier interview/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Audit via AI|Regenerate/ })).not.toBeInTheDocument();
  });

  it("links the doc a finished audit wrote, and the memory's run line ignores the audit", async () => {
    const auditPlay: ListedPlay = { ...interviewPlay, id: "play-audit", label: "Audit via AI", description: "Audits the code.", builtin_key: "audit" };
    const followUp = waitingTrail({ id: "tr-0", state: "done", question: null, ended_at: "2026-10-03T10:00:00Z" });
    const audit = waitingTrail({ id: "tr-a", play_id: "play-audit", play_label: "Audit via AI", state: "done", question: null, started_at: "2026-10-04T09:00:00Z", ended_at: "2026-10-04T09:30:00Z" });
    const doc = (id: string, title: string, created_at: string, created_by = "u-1") => ({
      id, project_id: "p-1", folder_id: "f-1", title, version: 1, archived: false, locked: false, can_open: true, created_at, updated_at: created_at, created_by,
    });
    mockApi({ memories: [{ ...interview, updated_at: "2026-10-03T10:00:00Z" }], plays: [auditPlay, interviewPlay], trails: () => [audit, followUp] });
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (url: string, config?: unknown) => {
      if (url === "/api/docs")
        return {
          data: [
            doc("doc-early", "Audit of Old app, 2026-10-03", "2026-10-03T09:10:00Z"),
            doc("doc-a", "Audit of Old app, 2026-10-04", "2026-10-04T09:25:00Z"),
            doc("doc-other", "Notes", "2026-10-04T09:20:00Z", "u-2"),
          ],
        };
      return base(url, config as never);
    });
    renderPage();

    expect(await screen.findByText("Audit written")).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "· Audit of Old app, 2026-10-04" })).toHaveAttribute("href", expect.stringContaining("doc-a"));
    expect(screen.getByText("Memory ready")).toBeInTheDocument();
    expect(screen.queryByText("Run finished")).not.toBeInTheDocument();
  });

  it("shows a running audit beside a memory that stays ready, with only the audit's Stop", async () => {
    const auditPlay: ListedPlay = { ...interviewPlay, id: "play-audit", label: "Audit via AI", description: "Audits the code.", builtin_key: "audit" };
    const audit = waitingTrail({ id: "tr-a", play_id: "play-audit", play_label: "Audit via AI", state: "running", question: null });
    mockApi({ memories: [interview], plays: [auditPlay, interviewPlay], trails: () => [audit] });
    const base = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (url: string, config?: unknown) =>
      url === "/api/auth/me" ? { data: { user: { id: "u-1" } } } : base(url, config as never),
    );
    renderPage();

    expect(await screen.findByText("Auditing")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Stop Audit via AI" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Interview|Regenerate/ })).not.toBeInTheDocument();
    expect(screen.getByText("Memory ready")).toBeInTheDocument();
  });

  it("marks the memory out of date once an answer changes, and clears it once a run regenerates it", async () => {
    const client = testClient();
    let trails = [waitingTrail({ id: "tr-0", state: "done", question: null, ended_at: "2026-10-03T10:00:00Z" })];
    let answers = [stored(0, organised.text, { answered_at: "2026-10-03T09:00:00Z" }), stored(0, testing.text, { answered_at: "2026-10-03T09:00:00Z" })];
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/projects") return { data: [project] };
      if (url === "/api/plays/runs") return { data: trails };
      if (url === "/api/memories") return { data: [{ ...interview, updated_at: "2026-10-03T10:00:00Z" }] };
      if (url === "/api/memories/interview-template") return { data: { questions: [organised, testing] } };
      if (url === "/api/memories/interview-answers") return { data: answers };
      if (url === "/api/workspaces/ws-1/plays/applicable") return { data: [interviewPlay] };
      return { data: [] };
    });
    vi.mocked(api.put).mockImplementation(async () => {
      answers = [stored(0, organised.text, { text: "", selected: ["Feature folders"], answered_at: "2026-10-03T11:00:00Z" }), answers[1]!];
      return { data: answers[0] };
    });
    const user = userEvent.setup();
    renderPage(undefined, client);

    expect(await screen.findByRole("button", { name: /^Regenerate$/ })).toBeInTheDocument();
    expect(screen.queryByRole("img", { name: "out of date" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /How is the code organised\?/ }));
    await user.click(screen.getByRole("radio", { name: "Feature folders" }));
    await user.click(screen.getByRole("button", { name: "Next" }));

    expect(await screen.findByRole("button", { name: /Regenerate the memory/ })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "out of date" })).toBeInTheDocument();
    expect(screen.getByText("· 1 answer changed since the memory was written")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Done" })).not.toBeInTheDocument();

    trails = [waitingTrail({ id: "tr-1", state: "done", question: null, ended_at: "2026-10-03T11:05:00Z" }), ...trails];
    await client.invalidateQueries();

    expect(await screen.findByRole("button", { name: /^Regenerate$/ })).toBeInTheDocument();
    expect(screen.queryByRole("img", { name: "out of date" })).not.toBeInTheDocument();
  });

  it("keeps the memory out of date after a hand edit, since only a run reads the changed answer", async () => {
    mockApi({
      memories: [{ ...interview, updated_at: "2026-10-03T12:00:00Z" }],
      answers: [stored(0, organised.text, { answered_at: "2026-10-03T11:00:00Z" })],
      plays: [interviewPlay],
      trails: () => [waitingTrail({ state: "done", question: null, ended_at: "2026-10-03T10:00:00Z" })],
    });
    renderPage();
    expect(await screen.findByRole("button", { name: /Regenerate the memory/ })).toBeInTheDocument();
  });

  it("offers Regenerate the memory for a memory from before its questions once one is answered", async () => {
    mockApi({ memories: [interview], answers: [stored(0, organised.text, { answered_at: "2026-10-03T11:00:00Z" })], plays: [interviewPlay] });
    renderPage();
    expect(await screen.findByRole("button", { name: /Regenerate the memory/ })).toBeInTheDocument();
    expect(screen.getByText("· 1 answer changed since the memory was written")).toBeInTheDocument();
  });

  it("offers Done again after a run that failed before writing the memory", async () => {
    mockApi({
      answers: [stored(0, organised.text), stored(0, testing.text), stored(1, "Where do fixtures live?", { text: "test/" })],
      plays: [interviewPlay],
      trails: () => [waitingTrail({ state: "failed", question: null, ended_at: "2026-10-03T10:00:00Z" })],
    });
    renderPage();
    expect(await screen.findByText("Run failed")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Done" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Regenerate/ })).not.toBeInTheDocument();
  });

  it("shows a waiting run's question as the next round, opened with its recommended option picked", async () => {
    mockApi({ answers: [stored(0, organised.text), stored(0, testing.text)], trails: () => [waitingTrail()] });
    renderPage();

    expect(await section(/Which test runner\?/)).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: /Follow-ups, round 1/ })).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: /Initial questions/ })).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByText("Follow-up 1 of 2")).toBeInTheDocument();
    expect(screen.getByText("ci.yml runs both bun test and vitest.")).toBeInTheDocument();
    expect(screen.queryByText("Tests")).not.toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Vitest (Recommended)" })).toBeChecked();
    expect(screen.queryByRole("button", { name: /Done/ })).not.toBeInTheDocument();
  });

  it("sends the whole round on the trail, then shows the stored round in its place", async () => {
    let trail = waitingTrail();
    let answers = [stored(0, organised.text), stored(0, testing.text)];
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/projects") return { data: [project] };
      if (url === "/api/auth/me") return { data: { user: { id: "u-1" } } };
      if (url === "/api/plays/runs") return { data: [trail] };
      if (url === "/api/memories/interview-template") return { data: { questions: [organised, testing] } };
      if (url === "/api/memories/interview-answers") return { data: answers };
      return { data: [] };
    });
    vi.mocked(api.post).mockImplementation(async () => {
      trail = waitingTrail({ state: "running", question: null });
      answers = [
        ...answers,
        stored(1, "Which test runner?", { why: "ci.yml runs both bun test and vitest.", selected: ["Vitest (Recommended)"], text: "" }),
        stored(1, "What coverage floor?", { text: "85" }),
      ];
      return { data: trail };
    });
    const user = userEvent.setup();
    renderPage();

    await user.click(await screen.findByRole("button", { name: "Next" }));
    expect(api.post).not.toHaveBeenCalled();
    expect(await section(/What coverage floor\?/)).toHaveAttribute("aria-expanded", "true");
    await user.type(screen.getByRole("textbox", { name: "Your answer" }), "85");
    await user.click(screen.getByRole("button", { name: "Next" }));

    expect(api.post).toHaveBeenCalledWith("/api/plays/runs/tr-1/answer", {
      request_id: "req-1",
      answers: { runner: { selected: ["vitest"] }, floor: { text: "85" } },
    });
    expect(await screen.findByText("85")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Follow-ups, round 1/ })).toHaveTextContent("2/2");
    expect(screen.queryByRole("radio", { name: "Vitest (Recommended)" })).not.toBeInTheDocument();
  });

  it("sends a skipped live follow-up as Skipped, which the harness accepts where an empty answer may not be", async () => {
    mockApi({ answers: [stored(0, organised.text), stored(0, testing.text)], trails: () => [waitingTrail()] });
    vi.mocked(api.post).mockResolvedValue({ data: waitingTrail({ state: "running", question: null }) });
    const user = userEvent.setup();
    renderPage();

    await section(/Which test runner\?/);
    await user.click(screen.getByRole("button", { name: "Skip" }));
    expect(await section(/Which test runner\?/)).toHaveTextContent("Skipped");
    await user.type(screen.getByRole("textbox", { name: "Your answer" }), "85");
    await user.click(screen.getByRole("button", { name: "Next" }));

    expect(api.post).toHaveBeenCalledWith("/api/plays/runs/tr-1/answer", {
      request_id: "req-1",
      answers: { runner: { text: "Skipped" }, floor: { text: "85" } },
    });
  });
});
