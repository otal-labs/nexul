import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { TicketMergeSheet } from "@/components/board/TicketMergeSheet";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn(), delete: jest.fn() } }));

const mockBack = jest.fn();
const mockSetParams = jest.fn();
let mockParams: Record<string, string>;
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack, setParams: mockSetParams }),
  useLocalSearchParams: () => mockParams,
}));

const renderSheet = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <TicketMergeSheet />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockBack.mockReset();
  mockSetParams.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.delete).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Developer", permissions: ["tickets:write"], show_locked_actions: false };
    if (url === "/api/projects/p-1") return { id: "p-1", prefix: "ACME", name: "Acme App" };
    if (url.startsWith("/api/tickets?project_id=p-1")) return [
      { id: "dup", project_id: "p-1", number: 4, title: "Login button does nothing" },
      { id: "orig", project_id: "p-1", number: 2, title: "Sign-in fails on Android" },
    ];
    return null;
  });
});

describe("TicketMergeSheet", () => {
  test("a refused merge shows the server's reason and keeps the sheet open", async () => {
    mockParams = { action: "merge", ticketId: "dup", projectId: "p-1", intoId: "orig", intoKey: "ACME-2" };
    jest.mocked(api.post).mockRejectedValue(new ApiError(409, { message: "ACME-2 is itself merged" }, "POST failed: 409"));
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Merge" }));

    expect(await screen.findByText(/itself merged/)).toBeTruthy();
    expect(mockBack).not.toHaveBeenCalled();
  });

  test("Merge into… lists the project's other tickets and picks one by its key", async () => {
    mockParams = { action: "merge", ticketId: "dup", projectId: "p-1" };
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "ACME-2 Sign-in fails on Android" }));

    expect(screen.queryByText("Login button does nothing")).toBeNull();
    expect(mockSetParams).toHaveBeenCalledWith({ intoId: "orig", intoKey: "ACME-2" });
  });

  test("un-merging from the ticket it went into reopens the duplicate, not the target", async () => {
    mockParams = { action: "unmerge", ticketId: "dup", projectId: "p-1", intoId: "orig", intoKey: "this ticket", key: "ACME-4" };
    jest.mocked(api.delete).mockResolvedValue(null);
    await renderSheet();
    expect(await screen.findByText("Un-merge ACME-4?")).toBeTruthy();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Un-merge" }));

    expect(api.delete).toHaveBeenCalledWith("/api/tickets/dup/merge");
    expect(mockBack).toHaveBeenCalled();
  });
});
