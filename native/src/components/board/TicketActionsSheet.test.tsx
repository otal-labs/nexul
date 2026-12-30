import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import { api } from "@/api/client";
import { TicketActionsSheet } from "@/components/board/TicketActionsSheet";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), patch: jest.fn(), delete: jest.fn() } }));

const mockPush = jest.fn();
const mockBack = jest.fn();
jest.mock("expo-router", () => ({
  useRouter: () => ({ push: mockPush, back: mockBack }),
  useLocalSearchParams: () => ({ ticketId: "t-1" }),
}));

const ticket = { id: "t-1", project_id: "p-1", number: 12, title: "Fix login", developer: "bob", tester: "", updated_at: "2026-12-19T10:00:00Z", claim: { by: "alice" } };
let role: object;
let links: object;

const renderSheet = async () => {
  await render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <TicketActionsSheet />
    </QueryClientProvider>,
  );
  await screen.findByText("ACME-12 in Acme App");
  await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
  await act(async () => {});
};

beforeEach(() => {
  role = { role_name: "Developer", permissions: ["tickets:write"], show_locked_actions: false };
  links = { parent: null, children: [] };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  mockPush.mockReset();
  mockBack.mockReset();
  jest.mocked(api.patch).mockReset().mockResolvedValue(ticket);
  jest.mocked(api.delete).mockReset().mockResolvedValue(ticket);
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return role;
    if (url === "/api/auth/me") return { user: { id: "u-1", login: "carol" } };
    if (url === "/api/tickets/t-1") return ticket;
    if (url === "/api/tickets/t-1/ticket-links") return links;
    if (url === "/api/projects/p-1") return { id: "p-1", prefix: "ACME", name: "Acme App" };
    throw new Error(`unexpected GET ${url}`);
  });
});

test("a role that reads why it can't is told for each act, and a tap on one sends nothing", async () => {
  role = { role_name: "Client", permissions: ["tickets:read"], show_locked_actions: true };
  await renderSheet();

  expect(screen.getByText("Your role can't assign tickets")).toBeTruthy();
  expect(screen.getByText("Your role can't merge tickets")).toBeTruthy();
  expect(screen.getByText("Your role can't release a ticket's claim")).toBeTruthy();

  await userEvent.setup().press(screen.getByRole("button", { name: "Release claim" }));
  expect(api.delete).not.toHaveBeenCalled();
  expect(mockBack).not.toHaveBeenCalled();
});

test("a ticket someone else holds can be taken, and its lapsed claim released", async () => {
  await renderSheet();
  const user = userEvent.setup();

  await user.press(screen.getByRole("button", { name: "Assign to me" }));
  expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/developer", { login: "carol" }, 15_000);

  await user.press(screen.getByRole("button", { name: "Release claim" }));
  expect(api.delete).toHaveBeenCalledWith("/api/tickets/t-1/claim", 15_000);
  expect(mockBack).toHaveBeenCalledTimes(2);
});

test("a ticket already merged away isn't offered another merge", async () => {
  links = { parent: null, children: [], merged_into: { id: "t-2", project_id: "p-1", prefix: "ACME", number: 2, title: "Sign-in fails", status: "st-1", done: false, finished: false } };
  await renderSheet();

  expect(screen.getByRole("button", { name: "Assign to me" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Merge into…" })).toBeNull();
});
