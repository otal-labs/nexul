import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { ReleasesScreen } from "@/components/release/ReleasesScreen";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({
  Stack: { Screen: () => null },
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
  useLocalSearchParams: () => ({ projectId: "p-2" }),
}));

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe("ReleasesScreen", () => {
  test("a link to the releases of a project the viewer can't read says not found, not the server's error", async () => {
    jest.mocked(api.get).mockImplementation((url: string) => {
      if (url === "/api/workspaces") return Promise.resolve([{ id: "ws-1", name: "Acme" }]);
      if (url.startsWith("/api/projects?")) return Promise.resolve([]);
      return Promise.reject(new ApiError(404, { message: "not found", code: "NOT_FOUND" }, "GET failed: 404"));
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await render(
      <QueryClientProvider client={client}>
        <ReleasesScreen />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("This project doesn't exist or you can't open it.")).toBeTruthy();
    expect(screen.queryByText("not found")).toBeNull();
  });
});
