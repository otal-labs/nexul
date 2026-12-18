import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { PurgeDocSheet } from "@/components/docs/PurgeDocSheet";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), delete: jest.fn() } }));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack }),
  useLocalSearchParams: () => ({ docId: "doc-1", projectId: "p-1" }),
}));

const me: MyWorkspaceInfo = { role_name: "Developer", permissions: ["docs:read", "docs:delete"], show_locked_actions: false };
const trashed = { id: "doc-1", project_id: "p-1", title: "Pricing notes", deleted_at: "2026-12-17T00:00:00Z", deleted_by: "u-2", purge_at: "2027-01-16T00:00:00Z" };

const renderSheet = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <PurgeDocSheet />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockBack.mockReset();
  jest.mocked(api.delete).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/docs/trash?project_id=p-1&limit=100") return { items: [trashed], total: 1 };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("PurgeDocSheet", () => {
  test("a refused delete shows the server's reason and keeps the sheet open", async () => {
    jest.mocked(api.delete).mockRejectedValue(new ApiError(403, { message: "delete a doc for good from the Trash, signed in as yourself" }, "DELETE failed: 403"));
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Delete for good" }));

    expect(await screen.findByText(/signed in as yourself/)).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("names the doc, deletes it for good and dismisses", async () => {
    jest.mocked(api.delete).mockResolvedValue(null);
    await renderSheet();
    expect(await screen.findByText('Delete "Pricing notes" for good?')).toBeTruthy();

    await userEvent.setup().press(screen.getByRole("button", { name: "Delete for good" }));

    expect(api.delete).toHaveBeenCalledWith("/api/docs/trash/doc-1");
    expect(mockBack).toHaveBeenCalled();
  });

  test("Keep in the trash dismisses without deleting", async () => {
    await renderSheet();

    await userEvent.setup().press(screen.getByRole("button", { name: "Keep in the trash" }));

    expect(api.delete).not.toHaveBeenCalled();
    expect(mockBack).toHaveBeenCalled();
  });
});
