import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react-native";

import type { FeedbackBoardView, FeedbackRequest } from "@nexul/client-core/feedbackBoard";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { FeedbackBoardSection } from "@/components/project/FeedbackBoardSection";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("expo-clipboard", () => ({ setStringAsync: jest.fn(async () => true) }));
jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn(), post: jest.fn() } }));

notifyManager.setScheduler((callback) => callback());

const board = { project_id: "p-1", title: "Acme ideas", public: false, updated_at: "2026-12-20T10:00:00Z" };
const darkMode: FeedbackRequest = { id: "r-1", title: "Dark mode", body: "", votes: 12, comments: 3, state: "open", archived: false, created_at: "2026-12-19T10:00:00Z" };
let view: FeedbackBoardView;
let me: MyWorkspaceInfo;

const renderSection = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <FeedbackBoardSection projectId="p-1" />
    </QueryClientProvider>,
  );
  await screen.findByRole("switch", { name: "Public" });
  return client;
};

beforeEach(() => {
  view = { board, requests: [darkMode] };
  me = { role_name: "Owner", permissions: ["tickets:read", "tickets:publish"], show_locked_actions: true };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.put).mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "u-1" } };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/projects/p-1/feedback-board") return view;
    if (url === "/api/docs/publishing") return { proxy_untrusted: false };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("FeedbackBoardSection", () => {
  test("a refused promote says why and keeps the request promotable", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "publishing needs your own signed-in session" }, "POST failed: 403"));
    await renderSection();

    await act(async () => fireEvent.press(await screen.findByRole("button", { name: "Promote Dark mode" })));

    expect(api.post).toHaveBeenCalledWith("/api/projects/p-1/feedback-board/requests/r-1/ticket");
    expect(await screen.findByText("publishing needs your own signed-in session")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Promote Dark mode" })).toBeTruthy();
  });

  test("a refused switch goes back off and says why", async () => {
    jest.mocked(api.put).mockRejectedValue(new ApiError(403, { message: "publishing needs your own signed-in session" }, "PUT failed: 403"));
    await renderSection();
    const toggle = screen.getByRole("switch", { name: "Public" });
    await waitFor(() => expect(toggle).toBeEnabled());

    await act(async () => fireEvent(toggle, "valueChange", true));

    expect(await screen.findByText("publishing needs your own signed-in session")).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Public" }).props.value).toBe(false);
    expect(screen.queryByText("Address")).toBeNull();
  });

  test("an emptied title saves nothing and goes back to the saved one, saying why", async () => {
    await renderSection();
    const field = screen.getByLabelText("Feedback board title");
    await waitFor(() => expect(field.props.editable).toBe(true));

    await act(async () => fireEvent(field, "endEditing", { nativeEvent: { text: "  " } }));

    expect(api.put).not.toHaveBeenCalled();
    expect(screen.getByText("Give the board a title")).toBeTruthy();
    expect(screen.getByLabelText("Feedback board title").props.defaultValue).toBe("Acme ideas");
  });

  test("a board without a title can't be switched on", async () => {
    view = { board: null, requests: [] };
    await renderSection();
    expect(screen.getByText("Give the board a title first.")).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Public" })).toBeDisabled();
    expect(screen.queryByText("Requests")).toBeNull();
  });

  test("a role that can't publish reads the requests and why it can't act, with nothing editable", async () => {
    me = { ...me, permissions: ["tickets:read"] };
    await renderSection();

    expect(await screen.findByText("Your role can't publish the feedback board")).toBeTruthy();
    expect(screen.getByRole("switch", { name: "Public" })).toBeDisabled();
    expect(screen.getByLabelText("Feedback board title").props.editable).toBe(false);
    expect(screen.getByText("12 votes · Open · 3 comments")).toBeTruthy();
    expect(api.get).not.toHaveBeenCalledWith("/api/docs/publishing");
  });

  test.each([
    ["Archive", "Dark mode", "r-1", true, "12 votes · Archived · 3 comments"],
    ["Restore", "Old idea", "r-2", false, "1 vote · Open"],
  ])("%s on %s sends its new state and the board shows it", async (verb, title, id, archived, line) => {
    const old: FeedbackRequest = { ...darkMode, id: "r-2", title: "Old idea", votes: 1, comments: 0, archived: true };
    view = { board, requests: [darkMode, old] };
    jest.mocked(api.put).mockImplementation(async () => {
      view = { board, requests: view.requests.map((r) => (r.id === id ? { ...r, archived } : r)) };
    });
    await renderSection();

    await act(async () => fireEvent.press(await screen.findByRole("button", { name: `${verb} ${title}` })));

    expect(api.put).toHaveBeenCalledWith(`/api/projects/p-1/feedback-board/requests/${id}`, { archived });
    expect(await screen.findByText(line)).toBeTruthy();
  });

  test("switching it on shows the address, and a frame brings a stranger's new request", async () => {
    jest.mocked(api.put).mockResolvedValue({ ...board, public: true, url: "/pub/feedback/abc123" });
    const client = await renderSection();
    const toggle = screen.getByRole("switch", { name: "Public" });
    await waitFor(() => expect(toggle).toBeEnabled());

    await act(async () => fireEvent(toggle, "valueChange", true));

    expect(api.put).toHaveBeenCalledWith("/api/projects/p-1/feedback-board", { title: "Acme ideas", public: true });
    expect(await screen.findByText(/\/pub\/feedback\/abc123$/)).toBeTruthy();

    view = { board: { ...board, public: true, url: "/pub/feedback/abc123" }, requests: [darkMode, { ...darkMode, id: "r-2", title: "CSV import", votes: 1, comments: 0 }] };
    await act(async () => dispatch(client)({ topic: "ticket.feedback_changed", type: "event", payload: { project_id: "p-1", request_id: "r-2", change: "posted" } }));
    expect(await screen.findByText("CSV import")).toBeTruthy();
    expect(screen.getByText("1 vote · Open")).toBeTruthy();
  });
});
