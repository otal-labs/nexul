import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { FailureLabelPickerScreen } from "@/components/board/FailureLabelPickerScreen";
import { getTicketKey } from "@/hooks/TicketHooks";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), put: jest.fn() } }));

const mockBack = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack }),
  useLocalSearchParams: () => ({ ticketId: "t-1", resultId: "r-2" }),
}));

notifyManager.setScheduler((callback) => callback());

const failed = (id: string, classification?: string) => ({ id, passed: false, author: "alice", heads: [], stale: false, attachments: [], created_at: "2026-12-01T00:00:00Z", classification });

const evidence = { heads: [], checks: [], proven: false, reports: [], tests: [failed("r-1", "flaky"), failed("r-2", "environment")] };

const renderPicker = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <FailureLabelPickerScreen />
    </QueryClientProvider>,
  );
  return client;
};

beforeEach(() => {
  mockBack.mockReset();
  jest.mocked(api.put).mockReset();
  jest.mocked(api.get).mockReset().mockResolvedValue(evidence);
});

test("a refused label keeps the sheet open with the server's reason and the old label ticked", async () => {
  jest.mocked(api.put).mockRejectedValue(new ApiError(403, { message: "Your role can't label a test result" }, "PUT failed: 403"));
  await renderPicker();

  await userEvent.setup().press(await screen.findByRole("radio", { name: "Product bug" }));

  expect(await screen.findByText(/Your role can't label a test result/)).toBeTruthy();
  expect(mockBack).not.toHaveBeenCalled();
  expect(screen.getByRole("radio", { name: "Environment", checked: true })).toBeTruthy();
});

test("labelling a failed result a product bug saves it and the ticket screen takes the ticket the server moved", async () => {
  jest.mocked(api.put).mockResolvedValue({ id: "t-1", project_id: "p-1", status: "in-progress", updated_at: "2026-12-02T00:00:00Z" });
  const client = await renderPicker();
  client.setQueryData([getTicketKey, "t-1", ""], { id: "t-1", project_id: "p-1", status: "testing", updated_at: "2026-12-01T00:00:00Z" });

  expect(await screen.findByRole("radio", { name: "Environment", checked: true })).toBeTruthy();
  await userEvent.setup().press(screen.getByRole("radio", { name: "Product bug" }));

  expect(api.put).toHaveBeenCalledWith("/api/tickets/t-1/tests/r-2/classification", { classification: "product_bug" });
  expect(mockBack).toHaveBeenCalled();
  expect(client.getQueryData<{ status: string }>([getTicketKey, "t-1", ""])?.status).toBe("in-progress");
});
