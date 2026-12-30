import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent } from "@testing-library/react-native";

import type { AccessReviewPerson } from "@nexul/client-core/accessReview";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { AccessReviewScreen } from "@/components/access/AccessReviewScreen";
import { dispatch } from "@/hooks/useLiveEvents";
import { useClockStore } from "@/stores/clockStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), patch: jest.fn(), delete: jest.fn() } }));
jest.mock("expo-router", () => ({ useRouter: () => ({ back: jest.fn() }) }));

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

const member: MyWorkspaceInfo = { role_name: "Member", permissions: [], show_locked_actions: true };

let client: QueryClient;
let account: { instance_owner: boolean; instance_permissions: string[] };

const renderScreen = (people: AccessReviewPerson[] = [alice]) => {
  jest.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { user: { id: "u-1" }, ...account };
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return member;
    if (url === "/api/team/u-2/without-owner") return { workspaces: [{ id: "ws-2", name: "Globex" }], others: 0 };
    if (url === "/api/notification-destinations?owner_id=u-2") return { destinations: [{ id: "d-1", name: "#ops", workspace_id: "ws-1", workspace_name: "Acme" }], others: 0 };
    return { items: people, total: people.length, stale_days: 30, has_more: false, next_offset: people.length };
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <AccessReviewScreen />
    </QueryClientProvider>,
  );
};

const open = async (name: string) => userEvent.press(await screen.findByRole("button", { name: new RegExp(`^${name}, `) }));

beforeEach(() => {
  account = { instance_owner: true, instance_permissions: [] };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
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
  await open("Alice Example");

  await user.press(await screen.findByRole("button", { name: "Disable" }));
  expect(await screen.findByText("Disable account?")).toBeTruthy();
  expect(screen.getByText("Alice Example will lose sign-in but keep their workspace access. Their computers are disconnected and their yes to run goals' pieces ends. This notification destination stops: #ops (Acme). This leaves Globex without an active Owner.")).toBeTruthy();
  await user.press(screen.getByRole("button", { name: "Cancel" }));
  expect(api.patch).not.toHaveBeenCalled();

  await user.press(screen.getByRole("button", { name: "Disable" }));
  await screen.findByText("Disable account?");
  await user.press(screen.getByRole("button", { name: "Disable" }));
  expect(api.patch).toHaveBeenCalledWith("/api/auth/accounts/u-2", { status: "disabled" });
});

test("Remove account counts the workspaces the account loses on a destructive button, then deletes it", async () => {
  jest.mocked(api.delete).mockResolvedValue({});
  await renderScreen([{ ...alice, roles: [...alice.roles, { workspace_name: "Acme", role_name: "Support", is_owner: false }] }]);
  const user = userEvent.setup();
  await open("Alice Example");

  await user.press(await screen.findByRole("button", { name: "Remove account" }));
  expect(await screen.findByText(/^Alice Example loses sign-in, their credentials, and access to 2 workspaces\./)).toBeTruthy();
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

test("a disabled account offers Reactivate and Remove, a removed one only Restore", async () => {
  await renderScreen([
    { ...alice, status: "disabled" },
    { ...alice, id: "u-3", login: "bob", name: "Bob Example", status: "removed" },
  ]);

  await open("Alice Example");
  expect(await screen.findByRole("button", { name: "Reactivate" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Remove account" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Disable" })).toBeNull();

  await open("Bob Example");
  expect(await screen.findByRole("button", { name: "Restore" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Disable" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Remove account" })).toBeNull();
});

test("the viewer's own row offers neither Disable nor Remove account", async () => {
  await renderScreen([alice, { ...alice, id: "u-1", login: "bob", name: "Bob Example" }]);

  await open("Alice Example");
  expect(await screen.findByRole("button", { name: "Disable" })).toBeTruthy();

  await open("Bob Example");
  expect(screen.queryByRole("button", { name: "Disable" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Remove account" })).toBeNull();
});

test("a reviewer holding only accounts:read sees Disable and Remove locked, saying why", async () => {
  account = { instance_owner: false, instance_permissions: ["accounts:read"] };
  await renderScreen();
  await open("Alice Example");

  expect(await screen.findByRole("button", { name: "Disable" })).toHaveProp("accessibilityHint", "Your role can't disable accounts");
  expect(screen.getByRole("button", { name: "Remove account" })).toHaveProp("accessibilityHint", "Your role can't remove accounts");
});

test("a refused Disable says why and keeps the question open", async () => {
  jest.mocked(api.patch).mockRejectedValue(new ApiError(409, { message: "the last owner can't be disabled" }, "PATCH failed: 409"));
  await renderScreen();
  const user = userEvent.setup();
  await open("Alice Example");

  await user.press(await screen.findByRole("button", { name: "Disable" }));
  await screen.findByText("Disable account?");
  await user.press(screen.getByRole("button", { name: "Disable" }));

  expect(await screen.findByText("the last owner can't be disabled")).toBeTruthy();
  expect(screen.getByText("Disable account?")).toBeTruthy();
});

test("when an account last signed in moves with the clock", async () => {
  const now = jest.spyOn(Date, "now").mockReturnValue(Date.parse("2026-12-30T10:05:00Z"));
  useClockStore.getState().tick();
  await renderScreen([{ ...alice, signed_in_at: "2026-12-30T10:00:00Z" }]);
  expect(await screen.findByRole("button", { name: /Signed in 5m ago/ })).toBeTruthy();

  now.mockReturnValue(Date.parse("2026-12-30T12:05:00Z"));
  await act(async () => useClockStore.getState().tick());

  expect(screen.getByRole("button", { name: /Signed in 2h ago/ })).toBeTruthy();
  now.mockRestore();
});
