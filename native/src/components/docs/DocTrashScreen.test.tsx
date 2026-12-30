import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DocTrashScreen } from "@/components/docs/DocTrashScreen";
import type { TrashedDoc } from "@/models/Doc";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), delete: jest.fn() } }));

const mockPush = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ push: mockPush }) }));

const trashed: TrashedDoc = {
  id: "doc-1",
  project_id: "p-1",
  folder_id: "f-1",
  title: "Pricing notes",
  version: 4,
  archived: false,
  updated_at: "2026-12-01T00:00:00Z",
  deleted_at: new Date().toISOString(),
  deleted_by: "u-2",
  purge_at: "2027-01-17T09:00:00Z",
};

let me: MyWorkspaceInfo;
let trash: TrashedDoc[];

const renderScreen = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DocTrashScreen projectId="p-1" />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  me = { role_name: "Developer", permissions: ["docs:read", "docs:write", "docs:delete"], show_locked_actions: false };
  trash = [trashed];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockPush.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.delete).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/workspaces/ws-1/people") return { people: [{ user_id: "u-2", login: "alice", display_name: "Alice", avatar_url: "" }] };
    if (url === "/api/projects?workspace_id=ws-1") return [{ id: "p-1", name: "Checkout", prefix: "CHK" }];
    if (url === "/api/docs/trash?project_id=p-1&limit=100") return { items: trash, total: trash.length };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("DocTrashScreen", () => {
  test("a refused restore shows the server's reason and keeps the doc in the trash", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "your role can't delete docs" }, "POST failed: 403"));
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Restore Pricing notes" }));

    expect(await screen.findByText(/can't delete docs/)).toBeTruthy();
    expect(screen.getByText("Pricing notes")).toBeTruthy();
  });

  test("Delete for good asks first, sending nothing until the sheet confirms", async () => {
    await renderScreen();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Delete Pricing notes for good" }));

    expect(mockPush).toHaveBeenCalledWith({ pathname: "/more/docs/purge", params: { docId: "doc-1", projectId: "p-1" } });
    expect(api.delete).not.toHaveBeenCalled();
  });

  test("names who deleted a doc, and a restore takes it out of the trash", async () => {
    jest.mocked(api.post).mockImplementation(async () => {
      trash = [];
      return trashed;
    });
    await renderScreen();
    expect(await screen.findByText(/Deleted by Alice/)).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("button", { name: "Restore Pricing notes" }));

    expect(api.post).toHaveBeenCalledWith("/api/docs/trash/doc-1/restore");
    expect(await screen.findByText("The trash is empty")).toBeTruthy();
  });

  test("a role that can't delete docs gets neither Restore nor Delete for good", async () => {
    me = { role_name: "Client", permissions: ["docs:read"], show_locked_actions: false };
    await renderScreen();

    await screen.findByText(/Deleted by Alice/);

    expect(screen.queryByRole("button", { name: "Restore Pricing notes" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Delete Pricing notes for good" })).toBeNull();
  });
});
