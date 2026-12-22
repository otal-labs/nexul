import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";

import type { Approval } from "@nexul/client-core/approval";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { ApprovalsScreen } from "@/components/approvals/ApprovalsScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useClockStore } from "@/stores/clockStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const waiting: Approval = {
  id: "a1",
  token_id: "tok-1",
  token_name: "Acme deploy bot",
  user_id: "me",
  tool: "stack_deploy",
  arguments: { stack: "web‮ppa" },
  status: "pending",
  created_at: "2026-12-21T10:00:00Z",
  expires_at: "2099-12-21T10:15:00Z",
};

const LIST = "/api/auth/approvals?token_id=tok-1&limit=20";

let client: QueryClient;

const renderScreen = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <ApprovalsScreen tokenId="tok-1" />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  useClockStore.setState({ now: new Date("2026-12-21T10:01:00Z").getTime() });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockResolvedValue({ items: [waiting], total: 1 });
});

describe("ApprovalsScreen", () => {
  test("a call answered elsewhere meanwhile shows the refusal, then the state that holds now", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(409, { message: "approval a1 is already approved", code: "CONFLICT" }, "POST failed: 409"));
    await renderScreen();
    await screen.findByText("Waiting for you");
    jest.mocked(api.get).mockResolvedValue({ items: [{ ...waiting, status: "approved" }], total: 1 });

    await userEvent.setup().press(screen.getByRole("button", { name: "Deny stack_deploy" }));

    expect(await screen.findByText("Approved")).toBeTruthy();
    expect(api.get).toHaveBeenLastCalledWith(LIST);
    expect(screen.queryByRole("button", { name: "Approve stack_deploy once" })).toBeNull();
  });

  test("shows the exact arguments with a reordering character escaped, and Deny tells the agent the reason", async () => {
    jest.mocked(api.post).mockResolvedValue({ ...waiting, status: "denied", reason: "wrong stack" });
    await renderScreen();
    expect(await screen.findByText(/"web\\u202eppa"/)).toBeTruthy();

    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Reason, if you deny it"), " wrong stack ");
    await user.press(screen.getByRole("button", { name: "Deny stack_deploy" }));

    expect(api.post).toHaveBeenCalledWith("/api/auth/approvals/a1/deny", { reason: "wrong stack" });
  });

  test("a call whose time runs out while the screen is open reads expired and takes no answer, though no frame says so", async () => {
    await renderScreen();
    expect(await screen.findByText("Waiting for you")).toBeTruthy();

    await act(() => useClockStore.setState({ now: new Date("2099-12-21T10:15:00Z").getTime() }));

    expect(screen.getByText("Expired")).toBeTruthy();
    expect(screen.getByText("Nothing waits. Each call runs only once you approve it.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve stack_deploy once" })).toBeNull();
  });

  test.each([
    ["approval.requested lists a call the token asked while the screen is open", "approval.requested", [waiting, { ...waiting, id: "a2", tool: "dns_record_create" }], "dns_record_create"],
    ["approval.decided shows a call answered on the web", "approval.decided", [{ ...waiting, status: "denied" as const }], "Denied"],
  ])("%s", async (_name, topic, items, shown) => {
    await renderScreen();
    await screen.findByText("Waiting for you");
    jest.mocked(api.get).mockResolvedValue({ items, total: items.length });

    await act(async () => dispatch(client)({ topic, type: "event", payload: { token_id: "tok-1", approval_id: "a2" } }));

    expect(await screen.findByText(shown)).toBeTruthy();
  });

  test("an approved call whose time ran out reads expired, not that it runs on the next call", async () => {
    jest.mocked(api.get).mockResolvedValue({ items: [{ ...waiting, status: "approved" }], total: 1 });
    await renderScreen();
    expect(await screen.findByText("Approved")).toBeTruthy();

    await act(() => useClockStore.setState({ now: new Date("2099-12-21T10:15:00Z").getTime() }));

    expect(screen.getByText("Expired")).toBeTruthy();
    expect(screen.queryByText(/runs once when the agent calls it again/)).toBeNull();
  });

  test("Approve once runs the call without the reason typed for a denial", async () => {
    jest.mocked(api.post).mockResolvedValue({ ...waiting, status: "approved" });
    await renderScreen();
    await screen.findByText("Waiting for you");

    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Reason, if you deny it"), "not sure");
    await user.press(screen.getByRole("button", { name: "Approve stack_deploy once" }));

    expect(api.post).toHaveBeenCalledWith("/api/auth/approvals/a1/approve", { reason: "" });
  });
});
