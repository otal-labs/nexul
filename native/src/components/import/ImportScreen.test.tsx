import type { Import } from "@nexul/client-core/imports";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ImportScreen } from "@/components/import/ImportScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }) }));

const anImport = (over: Partial<Import>): Import => ({
  id: "i-1",
  workspace_id: "ws-1",
  project_id: "p-1",
  source: "jira",
  from: "https://acme.atlassian.net/browse/SHOP",
  state: "ready",
  created_by: "u-1",
  total: 40,
  done: 0,
  failed: 0,
  report: { tickets: 40, comments: 1, docs: 0, people: [{ name: "Bob", email: "bob@example.com", member: "" }], statuses: [{ name: "To Do", kind: "backlog", column: "Open", new: false }], skipped: 0, files_copied: 0, files_linked: 0, unsupported: 0, relations_skipped: 0, failures: [] },
  created_at: "2026-12-21T10:00:00Z",
  updated_at: "2026-12-21T10:00:00Z",
  ...over,
});

let imports: Import[];
let client: QueryClient;
const importReads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url.startsWith("/api/imports")).length;

const renderScreen = async () => {
  jest.mocked(api.get).mockImplementation((url: string) => {
    if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
    if (url.startsWith("/api/imports?")) return Promise.resolve(imports);
    if (url.startsWith("/api/projects?")) return Promise.resolve([{ id: "p-1", name: "Acme Shop", prefix: "ACME" }]);
    if (url.startsWith("/api/workspaces/ws-1/people")) return Promise.resolve({ people: [] });
    return Promise.reject(new Error(`unexpected ${url}`));
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <ImportScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  jest.mocked(api.post).mockReset();
  imports = [];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("ImportScreen", () => {
  test("a refused scan keeps the form and says why", async () => {
    jest.mocked(api.post).mockRejectedValue(new Error("Jira refused the email and API token."));
    const user = userEvent.setup();
    await renderScreen();

    await user.press(await screen.findByRole("radio", { name: "Jira Cloud project" }));
    await user.press(await screen.findByRole("radio", { name: /Acme Shop/ }));
    await fireEvent.changeText(screen.getByLabelText("Jira project"), " https://acme.atlassian.net/browse/SHOP ");
    await fireEvent.changeText(screen.getByLabelText("Email and API token"), "alice@example.com:tok");
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Scan" })));

    expect(api.post).toHaveBeenCalledWith("/api/imports", {
      source: "jira",
      project_id: "p-1",
      from: "https://acme.atlassian.net/browse/SHOP",
      credential: "alice@example.com:tok",
    });
    expect(await screen.findByText("Jira refused the email and API token.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Scan" })).toBeTruthy();
  });

  test("a credential typed for one source is gone when another is picked", async () => {
    const user = userEvent.setup();
    await renderScreen();
    await user.press(await screen.findByRole("radio", { name: "Trello board" }));
    await fireEvent.changeText(screen.getByLabelText("API key and token"), "key:token");
    await user.press(screen.getByRole("radio", { name: "Jira Cloud project" }));

    expect(screen.getByLabelText("Email and API token").props.value).toBe("");
  });

  test("a token field never offers to be saved by autofill, and the link field is left alone", async () => {
    const user = userEvent.setup();
    await renderScreen();
    await user.press(await screen.findByRole("radio", { name: "Jira Cloud project" }));

    const token = screen.getByLabelText("Email and API token");
    expect(token.props).toMatchObject({ secureTextEntry: true, autoComplete: "off", importantForAutofill: "no" });
    expect(screen.getByLabelText("Jira project").props.importantForAutofill).toBeUndefined();
  });

  test("a confirmed scan moves on with each progress frame, with no refetch", async () => {
    imports = [anImport({})];
    jest.mocked(api.post).mockResolvedValue(anImport({ state: "importing" }));
    await renderScreen();

    expect(await screen.findByText("1 person matches no member who can open the project; their tickets stay unassigned and name them in the body.")).toBeTruthy();
    await act(async () => fireEvent.press(screen.getByRole("button", { name: "Import 40 tickets" })));
    expect(api.post).toHaveBeenCalledWith("/api/imports/i-1/confirm");
    expect(await screen.findByText("0/40")).toBeTruthy();

    const reads = importReads();
    await act(async () => dispatch(client)({ topic: "import.progress", type: "event", payload: { user_id: "u-1", import: anImport({ state: "importing", done: 20 }) } }));
    expect(await screen.findByText("20/40")).toBeTruthy();
    expect(importReads()).toBe(reads);
  });

  test("a progress frame that lands before the confirm's response keeps its counts on screen", async () => {
    imports = [anImport({})];
    let answer: (imp: Import) => void = () => {};
    jest.mocked(api.post).mockReturnValue(new Promise<Import>((resolve) => (answer = resolve)));
    await renderScreen();
    await act(async () => fireEvent.press(await screen.findByRole("button", { name: "Import 40 tickets" })));

    await act(async () => dispatch(client)({ topic: "import.progress", type: "event", payload: { user_id: "u-1", import: anImport({ state: "importing", done: 20 }) } }));
    expect(await screen.findByText("20/40")).toBeTruthy();
    await act(async () => answer(anImport({ state: "importing" })));
    await waitFor(() => expect(client.isMutating()).toBe(0));

    expect(await screen.findByText("20/40")).toBeTruthy();
  });

  test("cancelling the open import brings the form back and lists it as cancelled", async () => {
    imports = [anImport({})];
    jest.mocked(api.post).mockResolvedValue(anImport({ state: "cancelled" }));
    await renderScreen();

    await act(async () => fireEvent.press(await screen.findByRole("button", { name: "Cancel import" })));
    expect(api.post).toHaveBeenCalledWith("/api/imports/i-1/cancel");
    expect(await screen.findByRole("button", { name: "Scan" })).toBeTruthy();
    expect(screen.getByText("Cancelled")).toBeTruthy();
  });
});
