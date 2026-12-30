import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { StackDeploysScreen } from "@/components/deploys/StackDeploysScreen";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ push: jest.fn(), back: jest.fn() }), useLocalSearchParams: () => ({ id: "s-1" }) }));

test("loads the newest 25 and the next window behind one button, never the whole history up front", async () => {
  const history = Array.from({ length: 30 }, (_, i) => ({ id: `d-${i}`, stack_id: "s-1", image: `api:build-${30 - i}`, status: "healthy", created_at: "2026-09-28T10:00:00Z" }));
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [];
    if (url === "/api/stacks/s-1") return { id: "s-1", name: "api" };
    const offset = Number(/^\/api\/stacks\/s-1\/deploys\?.*offset=(\d+)/.exec(url)?.[1]);
    return { items: history.slice(offset, offset + 25), total: 30, last_healthy: history[0] };
  });
  await render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <StackDeploysScreen />
    </QueryClientProvider>,
  );

  expect(await screen.findByText("build-6")).toBeTruthy();
  expect(screen.queryByText("build-5")).toBeNull();
  await userEvent.press(screen.getByRole("button", { name: "Show 5 older" }));

  expect(await screen.findByText("build-1")).toBeTruthy();
  expect(api.get).toHaveBeenCalledWith("/api/stacks/s-1/deploys?limit=25&offset=25");
  expect(screen.queryByRole("button", { name: /older/ })).toBeNull();
});
