import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { DocsListScreen } from "@/components/docs/DocsListScreen";
import { useDocsProjectStore } from "@/stores/docsProjectStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({
  api: { get: jest.fn() },
}));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ push: mockPush }),
}));

const workspace = { id: "ws-1", name: "Acme" };
const projectA = { id: "proj-a", name: "Alpha", prefix: "AL" };
const projectB = { id: "proj-b", name: "Beta", prefix: "BE" };

const docA = {
  id: "doc-a",
  project_id: "proj-a",
  folder_id: "f-main",
  title: "Alpha spec",
  version: 1,
  archived: false,
  updated_at: new Date().toISOString(),
};

const renderScreen = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DocsListScreen />
    </QueryClientProvider>,
  );
};

const mockGet = (docsByProject: Record<string, unknown>, projects = [projectA, projectB], folders: unknown = []) => {
  jest.mocked(api.get).mockImplementation((path: string) => {
    if (path === "/api/workspaces") return Promise.resolve([workspace]);
    if (path === `/api/projects?workspace_id=${workspace.id}`) return Promise.resolve(projects);
    if (path.startsWith("/api/docs/folders?")) return folders instanceof Error ? Promise.reject(folders) : Promise.resolve(folders);
    const match = /project_id=([^&]+)/.exec(path);
    return Promise.resolve(match ? docsByProject[match[1] ?? ""] ?? [] : []);
  });
};

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  mockPush.mockReset();
  useDocsProjectStore.setState({ selectedProjectId: null });
});

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("DocsListScreen", () => {
  test("lists the first project's docs and opens a doc on tap", async () => {
    mockGet({ [projectA.id]: [docA] });
    await renderScreen();

    expect(await screen.findByText("Alpha")).toBeTruthy();
    expect(await screen.findByText("Alpha spec")).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("button", { name: /Alpha spec/ }));
    expect(mockPush).toHaveBeenCalledWith("/more/docs/doc-a");
  });

  test("docs stand under their folders, a nested one named by its path", async () => {
    const inFolder = (id: string, folder_id: string, title: string) => ({ ...docA, id, folder_id, title });
    const folders = [
      { id: "f-main", project_id: "proj-a", name: "Main", parent_id: "" },
      { id: "f-guides", project_id: "proj-a", name: "Guides", parent_id: "" },
      { id: "f-setup", project_id: "proj-a", name: "Setup", parent_id: "f-guides" },
    ];
    mockGet({ [projectA.id]: [inFolder("d-1", "f-setup", "Install"), docA, inFolder("d-2", "f-gone", "Loose note")] }, undefined, folders);
    await renderScreen();

    expect(await screen.findByRole("heading", { name: "Guides / Setup" })).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Guides" })).toBeNull();
    expect(screen.getAllByText(/^(Main|Guides \/ Setup|Install|Alpha spec|Loose note)$/).map((node) => node.props.children)).toEqual(["Loose note", "Main", "Alpha spec", "Guides / Setup", "Install"]);
  });

  test("folders that can't be read leave the docs in one plain list", async () => {
    mockGet({ [projectA.id]: [docA, { ...docA, id: "d-2", folder_id: "f-2", title: "Rollout" }] }, undefined, new Error("folders failed"));
    await renderScreen();

    expect(await screen.findByText("Rollout")).toBeTruthy();
    expect(screen.getByText("Alpha spec")).toBeTruthy();
    expect(screen.queryByText("folders failed")).toBeNull();
  });

  test("switching the selected project loads that project's docs", async () => {
    const docB = { ...docA, id: "doc-b", project_id: "proj-b", title: "Beta spec" };
    mockGet({ [projectA.id]: [docA], [projectB.id]: [docB] });
    await renderScreen();
    await screen.findByText("Alpha spec");

    await act(async () => useDocsProjectStore.getState().setSelectedProjectId(projectB.id));

    expect(await screen.findByText("Beta spec")).toBeTruthy();
    expect(screen.queryByText("Alpha spec")).toBeNull();
  });

  test("a project picked in another workspace gives way to this workspace's first project", async () => {
    const docOther = { ...docA, id: "doc-o", project_id: "proj-other", title: "Other workspace spec" };
    mockGet({ [projectA.id]: [docA], "proj-other": [docOther] });
    useDocsProjectStore.setState({ selectedProjectId: "proj-other" });
    await renderScreen();

    expect(await screen.findByText("Alpha spec")).toBeTruthy();
    expect(screen.queryByText("Other workspace spec")).toBeNull();
  });

  const withRole = (permissions: string[]) => {
    mockGet({ [projectA.id]: [] });
    const fallback = jest.mocked(api.get).getMockImplementation();
    jest.mocked(api.get).mockImplementation((path: string) => {
      if (path === "/api/workspaces/ws-1/me") return Promise.resolve({ role_name: "Member", permissions, show_locked_actions: false });
      if (path === "/api/docs/trash?project_id=proj-a&limit=100") return Promise.resolve({ items: [], total: 3 });
      return fallback?.(path) ?? Promise.reject(new Error(path));
    });
  };

  test("a role that deletes docs reaches the trash, with its count, even once every doc is in it", async () => {
    withRole(["docs:read", "docs:delete"]);
    await renderScreen();

    expect(await screen.findByText("3")).toBeTruthy();
    await userEvent.setup().press(screen.getByRole("button", { name: "Trash" }));

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/more/docs/trash", params: { projectId: "proj-a" } });
  });

  test("a role that can't delete docs gets no way into the trash", async () => {
    withRole(["docs:read"]);
    await renderScreen();
    await screen.findByText("No docs yet");
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    await act(async () => {});

    expect(screen.queryByRole("button", { name: "Trash" })).toBeNull();
    expect(api.get).not.toHaveBeenCalledWith("/api/docs/trash?project_id=proj-a&limit=100");
  });
});
