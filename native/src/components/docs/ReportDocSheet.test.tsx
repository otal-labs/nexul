import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { ReportDocSheet } from "@/components/docs/ReportDocSheet";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockBack = jest.fn();
const mockReplace = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ back: mockBack, replace: mockReplace }),
  useLocalSearchParams: () => ({ docId: "doc-1", projectId: "p-1" }),
}));

const me: MyWorkspaceInfo = { role_name: "Developer", permissions: ["docs:read", "tickets:write"], show_locked_actions: false };
const ticket = { id: "t-9", project_id: "p-1", title: "Feedback: Pricing notes", status: "open", updated_at: "2026-12-19T00:00:00Z" };

const renderSheet = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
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
  mockReplace.mockReset();
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return me;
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
    expect(mockReplace).toHaveBeenCalledWith("/board/ticket/t-9");
  });
});
