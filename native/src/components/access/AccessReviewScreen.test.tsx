import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";

import type { AccessReviewPerson } from "@nexul/client-core/accessReview";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { AccessReviewScreen } from "@/components/access/AccessReviewScreen";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), patch: jest.fn(), delete: jest.fn() } }));
jest.mock("expo-router", () => ({ Stack: { Screen: () => null } }));
jest.mock("@/hooks/useActionState", () => ({ useActionState: () => ({ state: "live" }) }));

const alice: AccessReviewPerson = {
  id: "u-2",
  login: "alice",
  name: "Alice Example",
  avatar_url: "",
  status: "active",
  created_at: "2026-09-01T00:00:00Z",
  signed_in_at: null,
  stale: true,
  roles: [
    { workspace_name: "Acme", role_name: "Member", is_owner: false },
    { workspace_name: "Globex", role_name: "Viewer", is_owner: false },
  ],
  tokens: [{ id: "t-1", name: "ci deploy", kind: "personal", project_ids: [], project_keys: [], created_at: "2026-09-01T00:00:00Z", last_used_at: null, stale: true }],
};

const reviewUrl = (days: number) => `/api/auth/access-review?stale_days=${days}&offset=0`;
const reads = (days: number) => jest.mocked(api.get).mock.calls.filter(([url]) => url === reviewUrl(days)).length;

let client: QueryClient;

const renderScreen = (people: AccessReviewPerson[] = [alice]) => {
  jest.mocked(api.get).mockImplementation(async () => ({ items: people, total: people.length, stale_days: 30, has_more: false, next_offset: people.length }));
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <AccessReviewScreen />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  jest.mocked(api.get).mockReset();
  jest.mocked(api.patch).mockReset();
  jest.mocked(api.delete).mockReset();
});

test("a viewer the server refuses gets the plain refusal and no account", async () => {
  jest.mocked(api.get).mockRejectedValue(new ApiError(403, { message: "forbidden" }, "GET failed: 403"));
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <AccessReviewScreen />
    </QueryClientProvider>,
  );

  expect(await screen.findByText("You can't review this instance's accounts.")).toBeTruthy();
  expect(screen.queryByText("Alice Example")).toBeNull();
});

test("Disable asks with the web's words and sends nothing until confirmed", async () => {
  jest.mocked(api.patch).mockResolvedValue({});
  await renderScreen();
  const user = userEvent.setup();

  await user.press(await screen.findByRole("button", { name: "Disable" }));
  expect(screen.getByText("Disable account?")).toBeTruthy();
  expect(screen.getByText("Alice Example will lose sign-in but keep their workspace access, and their computers are disconnected.")).toBeTruthy();
  await user.press(screen.getByRole("button", { name: "Cancel" }));
  expect(api.patch).not.toHaveBeenCalled();

  await user.press(screen.getByRole("button", { name: "Disable" }));
  await user.press(screen.getByRole("button", { name: "Disable" }));
  expect(api.patch).toHaveBeenCalledWith("/api/auth/accounts/u-2", { status: "disabled" });
});

test("Remove account counts the workspaces the account loses on a destructive button, then deletes it", async () => {
  jest.mocked(api.delete).mockResolvedValue({});
  await renderScreen();
  const user = userEvent.setup();

  await user.press(await screen.findByRole("button", { name: "Remove account" }));
  expect(screen.getByText(/^Alice Example loses sign-in, their credentials, and access to 2 workspaces\./)).toBeTruthy();
  const confirm = screen.getByRole("button", { name: "Remove account" });
  expect(String(confirm.props.className)).toMatch(/(^|\s)bg-destructive-fill(\s|$)/);
  await user.press(confirm);

  expect(api.delete).toHaveBeenCalledWith("/api/auth/accounts/u-2");
});

test("the window asks the server for its days, and an account frame refetches the review", async () => {
  await renderScreen();
  expect(await screen.findByText("Alice Example")).toBeTruthy();
  expect(screen.getByText("Member in Acme, Viewer in Globex")).toBeTruthy();

  await userEvent.setup().press(screen.getByText("60 days"));
  expect(reads(60)).toBe(1);

  await act(async () => dispatch(client)({ topic: "account.disabled", type: "event", payload: { account_id: "u-2" } }));
  expect(reads(60)).toBe(2);
});
