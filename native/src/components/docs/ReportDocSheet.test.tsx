import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, userEvent } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { ReportDocSheet } from "@/components/docs/ReportDocSheet";
import { getTicketsByProjectKey } from "@/hooks/TicketHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockBack = jest.fn();
const mockPush = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack, push: mockPush }),
  useLocalSearchParams: () => ({ docId: "doc-1", projectId: "p-1" }),
}));

const me: MyWorkspaceInfo = { role_name: "Developer", permissions: ["docs:read", "tickets:write"], show_locked_actions: false };
const ticket = { id: "t-9", project_id: "p-1", title: "Feedback: Pricing notes", status: "open", updated_at: "2026-12-19T00:00:00Z" };

const renderSheet = (client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) => {
  return render(
    <QueryClientProvider client={client}>
      <ReportDocSheet />
    </QueryClientProvider>,
  );
};

const write = async (text: string, quote = "") => {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("What's wrong?"), text);
  if (quote) await user.type(screen.getByLabelText("Passage (optional)"), quote);
  return user;
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockBack.mockReset();
  mockPush.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
    if (url === "/api/docs/doc-1") return { id: "doc-1", project_id: "p-1", title: "Pricing notes", body: "Pro costs 12 a month.\nTeams pay yearly." };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("ReportDocSheet", () => {
  test("a refused report shows the server's reason and keeps what was written", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "you can't write tickets in this project" }, "POST failed: 403"));
    await renderSheet();
    const user = await write("The prices are last year's");

    await user.press(await screen.findByRole("button", { name: "Send report" }));

    expect(await screen.findByText(/you can't write tickets in this project/)).toBeTruthy();
    expect(screen.getByDisplayValue("The prices are last year's")).toBeTruthy();
  });

  test("sends nothing until it says what's wrong, caps both fields as the web does, and sends them trimmed", async () => {
    jest.mocked(api.post).mockResolvedValue({ ticket, joined: false });
    await renderSheet();
    const send = await screen.findByRole("button", { name: "Send report" });
    expect(send).toBeDisabled();
    expect(screen.getByLabelText("What's wrong?").props.maxLength).toBe(4000);
    expect(screen.getByLabelText("Passage (optional)").props.maxLength).toBe(2000);

    const user = await write("  The prices are last year's ", " Pro costs 12 a month ");
    await user.press(send);

    expect(api.post).toHaveBeenCalledWith("/api/tickets/doc-feedback", { doc_id: "doc-1", text: "The prices are last year's", quote: "Pro costs 12 a month" });
  });

  test("Pick from the doc fills the passage with the words selected in the doc's text", async () => {
    jest.mocked(api.post).mockResolvedValue({ ticket, joined: false });
    await renderSheet();
    const user = await write("The price is last year's");

    await user.press(await screen.findByRole("button", { name: "Pick from the doc" }));
    expect(screen.getByRole("button", { name: "Use this passage" })).toBeDisabled();
    await fireEvent(screen.getByLabelText("Doc text"), "selectionChange", { nativeEvent: { selection: { start: 0, end: 12 } } });
    await user.press(screen.getByRole("button", { name: "Use this passage" }));
    await user.press(screen.getByRole("button", { name: "Send report" }));

    expect(api.post).toHaveBeenCalledWith("/api/tickets/doc-feedback", { doc_id: "doc-1", text: "The price is last year's", quote: "Pro costs 12" });
  });

  // The ticket.created frame refetches the board for a new ticket; taking it here as well sent a second GET.
  test.each([
    [false, false],
    [true, true],
  ])("a report that joined (%s) touches the board's list (%s)", async (joined, touched) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData([getTicketsByProjectKey, "p-1"], []);
    const invalidate = jest.spyOn(client, "invalidateQueries");
    const writes = jest.spyOn(client, "setQueriesData");
    jest.mocked(api.post).mockResolvedValue({ ticket, joined });
    await renderSheet(client);
    const user = await write("The prices are last year's");

    await user.press(await screen.findByRole("button", { name: "Send report" }));
    await screen.findByRole("button", { name: "Open the ticket" });

    const board = (calls: unknown[][]) => calls.filter(([filters]) => (filters as { queryKey?: unknown[] }).queryKey?.[0] === getTicketsByProjectKey).length;
    expect(board(invalidate.mock.calls) + board(writes.mock.calls) > 0).toBe(touched);
  });

  test.each([
    [false, "Feedback ticket opened"],
    [true, "Added to the open feedback ticket"],
  ])("a report that joined an open ticket (%s) says so, and can open the ticket", async (joined, title) => {
    jest.mocked(api.post).mockResolvedValue({ ticket, joined });
    await renderSheet();
    const user = await write("The prices are last year's");

    await user.press(await screen.findByRole("button", { name: "Send report" }));

    expect(await screen.findByText(title)).toBeTruthy();
    await user.press(screen.getByRole("button", { name: "Open the ticket" }));
    expect(mockBack).toHaveBeenCalledTimes(1);
    expect(mockPush).toHaveBeenCalledWith("/board/ticket/t-9", { withAnchor: true });
  });
});
