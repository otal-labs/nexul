import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { TraceScreen } from "@/components/chat/TraceScreen";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }), useLocalSearchParams: () => ({ id: "a-1", name: "trace.zip" }) }));

notifyManager.setScheduler((callback) => callback());

const renderScreen = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <TraceScreen />
    </QueryClientProvider>,
  );

test("a trace's steps read in order, each with the error it ended in", async () => {
  jest.mocked(api.get).mockResolvedValue({ failed: 1, truncated: true, steps: [{ title: "page.goto /login" }, { title: "expect toBeVisible", error: "Timed out 5000ms" }] });
  await renderScreen();

  expect(await screen.findByText("expect toBeVisible")).toBeTruthy();
  expect(screen.getByText("Timed out 5000ms")).toBeTruthy();
  expect(screen.getByText("Later steps left out")).toBeTruthy();
  expect(api.get).toHaveBeenCalledWith("/api/attachments/a-1/trace");
});

test("a zip that holds no trace says why, in the server's words", async () => {
  jest.mocked(api.get).mockRejectedValue(new ApiError(400, { message: "not a Playwright trace: the zip holds no .trace file" }, "GET failed: 400"));
  await renderScreen();

  expect(await screen.findByText(/not a Playwright trace/)).toBeTruthy();
});
