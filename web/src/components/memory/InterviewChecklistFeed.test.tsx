import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { InterviewChecklistFeed } from "@/components/memory/InterviewChecklistFeed";
import { buildSections, type InterviewAnswer } from "@/models/InterviewAnswer";
import type { InterviewDraft, InterviewSource } from "@/models/InterviewSource";
import type { InterviewQuestion } from "@/models/InterviewTemplate";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { makeTrail } from "@/test/makeTrail";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }));
vi.mock("@/api/client", () => ({ api: mocks, errorMessage: (e: Error) => e.message }));

const options = (...labels: string[]) => labels.map((label) => ({ label, description: "" }));
const questions: InterviewQuestion[] = [
  { text: "When are tests written?", hint: "", multi_select: false, options: options("Before the code", "With the change") },
  { text: "How is the code organised?", hint: "", multi_select: false, options: options("Layers", "Feature folders") },
];

const source: InterviewSource = {
  id: "s-1", workspace_id: "ws-1", project_id: "p-1", kind: "doc", ref: "d-1", label: "Engineering standards",
  stance: "follow", added_by: "u-1", added_at: "2026-10-01T10:00:00Z", updated_at: "2026-10-01T10:00:00Z",
};

const draft = (id: string, question: string, selected: string[], at: string): InterviewDraft => ({
  id, workspace_id: "ws-1", project_id: "p-1", question, selected, text: "", source_ids: ["s-1"],
  where: '"A change lands with its tests"', drafted_by: "u-1", drafted_at: at,
});

const answer = (question: string, selected: string[], at: string): InterviewAnswer => ({
  id: `a-${question}`, workspace_id: "ws-1", project_id: "p-1", round: 0, question, selected, text: "",
  skipped: false, answered_by: "u-1", answered_at: at,
});

const renderFeed = (answers: InterviewAnswer[], drafts: InterviewDraft[], asked = questions) =>
  render(
    <MemoryRouter>
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <InterviewChecklistFeed projectId="p-1" sections={buildSections(asked, answers, drafts, [source])} readOnly={false} hasMemory memoryWithoutAnswers={false} />
      </QueryClientProvider>
    </MemoryRouter>,
  );

beforeEach(() => {
  useChatDraftStore.setState({ drafts: {} });
  mocks.get.mockReset().mockResolvedValue({ data: [] });
  mocks.put.mockReset().mockImplementation((_url: string, body: object) => Promise.resolve({ data: { ...body, id: "a-new", answered_at: "" } }));
  mocks.delete.mockReset().mockResolvedValue({ data: undefined });
});

describe("InterviewChecklistFeed on a run's live follow-ups", () => {
  it.each([
    { who: "a teammate gets the options without the text box", me: "bob", box: false },
    { who: "its starter gets both", me: "alice", box: true },
  ])("$who", async ({ me, box }) => {
    const question = { request_id: "req-1", asked_at: "2026-10-10T10:00:00Z", questions: [{ id: "q1", text: "Which database?", options: [{ label: "SQLite" }, { label: "Postgres" }] }] };
    const trail = makeTrail({ id: "tr-1", play_id: "play-1", target_type: "interview", target_id: "p-1", starter_id: "alice", state: "waiting", question });
    mocks.get.mockImplementation((url: string) => {
      if (url === "/api/auth/me") return Promise.resolve({ data: { user: { id: me } } });
      return Promise.resolve({ data: url.startsWith("/api/plays/runs") ? [trail] : [] });
    });
    renderFeed([answer("When are tests written?", ["Before the code"], "2026-10-02T10:00:00Z"), answer("How is the code organised?", ["Layers"], "2026-10-02T10:00:00Z")], []);

    expect(await screen.findByRole("radio", { name: "Postgres" })).toBeInTheDocument();
    if (box) expect(await screen.findByRole("textbox")).toBeInTheDocument();
    if (!box) expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryAllByText(/^Pick an option\. To type an answer of your own, ask whoever started/)).toHaveLength(box ? 0 : 1);
  });
});

describe("an answer half typed", () => {
  const asked: InterviewQuestion[] = [{ text: "What is this project?", hint: "", multi_select: false, options: [] }];
  const field = () => screen.getByRole("textbox", { name: "Your answer" });

  it("is there again after another page, and gone once it is saved", async () => {
    const user = userEvent.setup();
    const first = renderFeed([], [], asked);
    await user.type(field(), "A shoe shop");
    first.unmount();

    const back = renderFeed([], [], asked);
    expect(field()).toHaveValue("A shoe shop");
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(mocks.put).toHaveBeenCalledWith(expect.any(String), expect.objectContaining({ text: "A shoe shop" }));
    await waitFor(() => expect(useChatDraftStore.getState().drafts).toEqual({}));
    back.unmount();
  });
});

describe("an answer sent as its page is left", () => {
  it("leaves no draft behind once the server has it", async () => {
    const user = userEvent.setup();
    let answered: (value: unknown) => void = () => {};
    mocks.put.mockImplementation(() => new Promise((resolve) => { answered = resolve; }));
    const view = renderFeed([], [], [{ text: "What is this project?", hint: "", multi_select: false, options: [] }]);
    await user.type(screen.getByRole("textbox", { name: "Your answer" }), "A shoe shop");
    await user.click(screen.getByRole("button", { name: "Next" }));
    view.unmount();
    expect(Object.keys(useChatDraftStore.getState().drafts)).toHaveLength(1);

    answered({ data: { id: "a-new", answered_at: "" } });
    await waitFor(() => expect(useChatDraftStore.getState().drafts).toEqual({}));
  });
});

describe("InterviewChecklistFeed with drafts", () => {
  it("opens a drafted question on the draft, with a link to each source it came from, and Keep draft confirms it", async () => {
    const user = userEvent.setup();
    renderFeed([], [draft("d-1", "When are tests written?", ["With the change"], "2026-10-02T10:00:00Z")]);
    expect(screen.getByRole("link", { name: /Engineering standards/ })).toHaveAttribute("href", "/acme/docs/d-1");
    expect(screen.getByText('"A change lands with its tests"')).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "With the change" })).toBeChecked();
    await user.click(screen.getByRole("radio", { name: "Before the code" }));
    expect(screen.getByRole("button", { name: "Next" })).toBeEnabled();
    await user.click(screen.getByRole("radio", { name: "With the change" }));
    await user.click(screen.getByRole("button", { name: "Keep draft" }));
    expect(mocks.put).toHaveBeenCalledWith("/api/memories/interview-answers", {
      project_id: "p-1", round: 0, question: "When are tests written?", selected: ["With the change"], text: "",
    });
  });

  it("shows a newer, different draft on an answer as a suggested change and Accept saves it", async () => {
    const user = userEvent.setup();
    renderFeed(
      [answer("When are tests written?", ["With the change"], "2026-10-02T10:00:00Z"), answer("How is the code organised?", ["Layers"], "2026-10-02T10:00:00Z")],
      [draft("d-2", "When are tests written?", ["Before the code"], "2026-10-03T10:00:00Z")],
    );
    expect(screen.getByText("1 of 2 answered")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "1 needs you" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /When are tests written/ })).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("Now").nextSibling).toHaveTextContent("With the change");
    expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(expect.arrayContaining(["+Add: Before the code", "−Remove: With the change"]));
    await user.click(screen.getByRole("button", { name: "Accept" }));
    expect(mocks.put).toHaveBeenCalledWith("/api/memories/interview-answers", {
      project_id: "p-1", round: 0, question: "When are tests written?", selected: ["Before the code"], text: "",
    });
  });

  it("dismisses a suggested change through the draft route", async () => {
    const user = userEvent.setup();
    renderFeed(
      [answer("When are tests written?", ["With the change"], "2026-10-02T10:00:00Z")],
      [draft("d-3", "When are tests written?", ["Before the code"], "2026-10-03T10:00:00Z")],
    );
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(mocks.delete).toHaveBeenCalledWith("/api/memories/interview-drafts/d-3");
    expect(mocks.put).not.toHaveBeenCalled();
  });

  it("gives a question without options a text box where Enter is a new line and Next saves", async () => {
    const user = userEvent.setup();
    const stack = "What languages and frameworks does this project use?";
    renderFeed([], [{ ...draft("d-5", stack, [], "2026-10-02T10:00:00Z"), text: "Go 1.24" }], [{ text: stack, hint: "", multi_select: false, options: [] }]);
    const box = screen.getByRole("textbox", { name: "Your answer" });
    expect(box.tagName).toBe("TEXTAREA");
    expect(box).toHaveValue("Go 1.24");
    await user.type(box, "{Enter}React 19");
    expect(mocks.put).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(mocks.put).toHaveBeenCalledWith("/api/memories/interview-answers", {
      project_id: "p-1", round: 0, question: stack, selected: [], text: "Go 1.24\nReact 19",
    });
  });

  const openBeforeItsDraft = () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const feed = (drafts: InterviewDraft[]) => (
      <MemoryRouter>
        <QueryClientProvider client={client}>
          <InterviewChecklistFeed projectId="p-1" sections={buildSections(questions, [], drafts, [source])} readOnly={false} hasMemory memoryWithoutAnswers={false} />
        </QueryClientProvider>
      </MemoryRouter>
    );
    const { rerender } = render(feed([]));
    return () => rerender(feed([draft("d-6", "When are tests written?", ["With the change"], "2026-10-02T10:00:00Z")]));
  };

  it("seeds the open card with a draft that arrives while it is open", () => {
    const landDraft = openBeforeItsDraft();
    expect(screen.getByRole("radio", { name: "With the change" })).not.toBeChecked();
    landDraft();
    expect(screen.getByRole("radio", { name: "With the change" })).toBeChecked();
    expect(screen.getByRole("button", { name: "Keep draft" })).toBeEnabled();
  });

  it("leaves an answer the person already picked alone when a draft arrives", async () => {
    const landDraft = openBeforeItsDraft();
    await userEvent.click(screen.getByRole("radio", { name: "Before the code" }));
    landDraft();
    expect(screen.getByRole("radio", { name: "Before the code" })).toBeChecked();
  });

  it("opens the next question once a confirmed draft saves, though the save turns the row confirmed first", async () => {
    const user = userEvent.setup();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const drafts = [draft("d-7", "When are tests written?", ["With the change"], "2026-10-02T10:00:00Z")];
    const feed = (answers: InterviewAnswer[]) => (
      <MemoryRouter>
        <QueryClientProvider client={client}>
          <InterviewChecklistFeed projectId="p-1" sections={buildSections(questions, answers, drafts, [source])} readOnly={false} hasMemory memoryWithoutAnswers={false} />
        </QueryClientProvider>
      </MemoryRouter>
    );
    let resolve: (value: { data: InterviewAnswer }) => void = () => {};
    mocks.put.mockReturnValue(new Promise((r) => (resolve = r)));
    const { rerender } = render(feed([]));
    await user.click(screen.getByRole("button", { name: "Keep draft" }));
    const saved = answer("When are tests written?", ["With the change"], "2026-10-02T11:00:00Z");
    rerender(feed([saved]));
    resolve({ data: saved });
    expect(await screen.findByRole("radio", { name: "Layers" })).toBeInTheDocument();
  });

  it("leaves an answer the person changed from an older draft alone", () => {
    renderFeed(
      [answer("When are tests written?", ["Before the code"], "2026-10-03T10:00:00Z")],
      [draft("d-4", "When are tests written?", ["With the change"], "2026-10-02T10:00:00Z")],
    );
    expect(screen.queryByText("Suggested change")).not.toBeInTheDocument();
  });
});
