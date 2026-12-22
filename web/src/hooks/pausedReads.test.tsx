import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { useFetchMessages, usePostMessage } from "@/hooks/ChatHooks";
import { ticketFollower, useFetchTicketsByProject, useSetTicketPriority } from "@/hooks/TicketHooks";
import type { Message } from "@/models/Chat";
import type { Ticket } from "@/models/Ticket";
import { followFrame } from "@/test/followFrame";

vi.mock("@/api/client", async (original) => ({
  ...(await original<typeof import("@/api/client")>()),
  api: { get: vi.fn(), post: vi.fn(), patch: vi.fn(), put: vi.fn(), delete: vi.fn() },
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const at = (s: number) => new Date(Date.UTC(2026, 9, 1, 10, 0, s)).toISOString();
const ticket = (id: string, over: Partial<Ticket> = {}): Ticket => ({
  id, project_id: "p-1", category_id: "", type_id: "", title: id, body: "", status: "open", position: 0, number: 1, doc_id: "", developer: "", tester: "",
  developer_id: "", tester_id: "", reporter: { kind: "user", login: "alice" }, due_on: "", created_at: at(0), updated_at: at(0), labels: [], ...over,
} as Ticket);
const message = (id: string, body = id): Message => ({ id, conversation_id: "c-1", author_id: "bob", author_kind: "user", body, mentions: null, created_at: at(1), updated_at: at(1) });

let client: QueryClient;
const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><MemoryRouter>{children}</MemoryRouter></QueryClientProvider>;
// A request the test answers itself, with what the server held when it was sent.
const held: (() => void)[] = [];
const gated = <T,>(read: () => T) => { const data = structuredClone(read()); return new Promise<{ data: T }>((r) => held.push(() => r({ data }))); };
const release = async () => { await act(async () => { while (held.length) held.shift()!(); await new Promise((r) => setTimeout(r, 0)); }); };

beforeEach(() => { client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 30_000 } } }); held.length = 0; vi.clearAllMocks(); });

it("a ticket a teammate files stays on the board when the viewer edits another one during its refetch", async () => {
  let server = [ticket("a")];
  vi.mocked(api.get).mockImplementation(() => gated(() => server) as never);
  const { result } = renderHook(() => ({ list: useFetchTicketsByProject("p-1"), edit: useSetTicketPriority() }), { wrapper });
  await release();
  server = [ticket("a"), ticket("b")];
  void followFrame(ticketFollower, "ticket.created", { ticket: ticket("b") }, client);
  await waitFor(() => expect(held).toHaveLength(1));
  vi.mocked(api.patch).mockImplementation(async () => { server = [ticket("a", { priority: "high" as never, updated_at: at(5) }), ticket("b")]; return { data: server[0] }; });
  await act(async () => { await result.current.edit.mutateAsync({ id: "a", priority: "high" as never }); });
  await release();
  await release();
  await waitFor(() => expect(result.current.list.data?.map((t) => t.id)).toEqual(server.map((t) => t.id)));
});

it("messages missed while offline show after a reconnect even when the viewer posts during the catch-up", async () => {
  let server = [message("m1")];
  vi.mocked(api.get).mockImplementation(() => gated(() => server) as never);
  const { result } = renderHook(() => ({ list: useFetchMessages("c-1"), post: usePostMessage("c-1") }), { wrapper });
  await release();
  server = [message("m1"), message("missed")];
  void client.invalidateQueries();
  await waitFor(() => expect(held).toHaveLength(1));
  vi.mocked(api.post).mockImplementation(async () => { const mine = { ...message("mine", "hi"), author_id: "" }; server = [...server, mine]; return { data: mine }; });
  await act(async () => { await result.current.post.mutateAsync({ body: "hi" }); });
  await release();
  await release();
  await waitFor(() => expect(result.current.list.data?.map((m) => m.id)).toEqual(["m1", "missed", "mine"]));
});

it("a thread still loading shows its messages after the viewer posts into it", async () => {
  let server = [message("m1")];
  vi.mocked(api.get).mockImplementation(() => gated(() => server) as never);
  const { result } = renderHook(() => ({ list: useFetchMessages("c-1"), post: usePostMessage("c-1") }), { wrapper });
  await waitFor(() => expect(held).toHaveLength(1));
  vi.mocked(api.post).mockImplementation(async () => { server = [message("m1"), message("mine", "hi")]; return { data: server[1] }; });
  await act(async () => { await result.current.post.mutateAsync({ body: "hi" }); });
  await release();
  await release();
  await waitFor(() => expect(result.current.list.data?.map((m) => m.id)).toEqual(["m1", "mine"]));
});

it("a message posted with nothing being read sends no request but its own", async () => {
  vi.mocked(api.get).mockImplementation(() => gated(() => [message("m1")]) as never);
  const { result } = renderHook(() => ({ list: useFetchMessages("c-1"), post: usePostMessage("c-1") }), { wrapper });
  await release();
  vi.mocked(api.get).mockClear();
  vi.mocked(api.post).mockResolvedValue({ data: message("mine", "hi") });
  await act(async () => { await result.current.post.mutateAsync({ body: "hi" }); });
  expect(api.get).not.toHaveBeenCalled();
});
