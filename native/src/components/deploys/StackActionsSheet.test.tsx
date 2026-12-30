import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { StackActionsSheet } from "@/components/deploys/StackActionsSheet";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
const mockReplace = jest.fn();
jest.mock("expo-router", () => ({ useRouter: () => ({ replace: mockReplace }), useLocalSearchParams: () => ({ stackId: "s-1" }) }));

test("offers only the plays the viewer may run, each opening its run sheet on this stack", async () => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/stacks/s-1") return { id: "s-1", project_id: "p-1", name: "api" };
    if (url === "/api/workspaces/ws-1/plays/applicable?project_id=p-1&type=stack")
      return [
        { id: "pl-1", label: "Investigate a crash", can_run: true },
        { id: "pl-2", label: "Rotate the keys", can_run: false },
      ];
    throw new Error(`unexpected GET ${url}`);
  });
  await render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <StackActionsSheet />
    </QueryClientProvider>,
  );

  await userEvent.press(await screen.findByRole("button", { name: "Investigate a crash" }));

  expect(mockReplace).toHaveBeenCalledWith({
    pathname: "/deploys/run-play",
    params: { playId: "pl-1", label: "Investigate a crash", targetType: "stack", targetId: "s-1", projectId: "p-1", stage: "" },
  });
  expect(screen.queryByText("Rotate the keys")).toBeNull();
});
