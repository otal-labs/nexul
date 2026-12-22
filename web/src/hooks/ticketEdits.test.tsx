import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { ticketFollower, useFetchTicketsByProject, useSetTicketPriority, useUpdateTicketStatus } from "@/hooks/TicketHooks";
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

let client: QueryClient;
const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><MemoryRouter>{children}</MemoryRouter></QueryClientProvider>;
// A request the test answers itself, with what the server held when it was sent.
const held: (() => void)[] = [];
const gated = <T,>(read: () => T) => { const data = structuredClone(read()); return new Promise<{ data: T }>((r) => held.push(() => r({ data }))); };
const release = async () => { await act(async () => { while (held.length) held.shift()!(); await new Promise((r) => setTimeout(r, 0)); }); };

beforeEach(() => { client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 30_000 } } }); held.length = 0; vi.clearAllMocks(); });

it("a slow answer from the same second as a teammate's later rename does not undo it", async () => {
  let server = [ticket("a")];
  vi.mocked(api.get).mockImplementation(() => gated(() => server) as never);
  const { result } = renderHook(() => ({ list: useFetchTicketsByProject("p-1"), edit: useSetTicketPriority() }), { wrapper });
  await release();
  let answer = () => {};
  vi.mocked(api.patch).mockImplementation(() => new Promise((yes) => { answer = () => yes({ data: ticket("a", { priority: "high" as never, updated_at: at(5) }) }); }));
  act(() => result.current.edit.mutate({ id: "a", priority: "high" as never }));
  await waitFor(() => expect(result.current.list.data?.[0]?.priority).toBe("high"));
  server = [ticket("a", { priority: "high" as never, title: "renamed", updated_at: at(5) })];
  await act(async () => { await followFrame(ticketFollower, "ticket.updated", { ticket: server[0] }, client); });
  await act(async () => { answer(); await new Promise((r) => setTimeout(r, 0)); });
  await release();
  await waitFor(() => expect(result.current.list.data?.[0]?.title).toBe("renamed"));
});

it("the first of two quick edits, once saved, leaves the second on screen until it is saved too", async () => {
  vi.mocked(api.get).mockImplementation(() => gated(() => [ticket("a")]) as never);
  const { result } = renderHook(() => ({ list: useFetchTicketsByProject("p-1"), move: useUpdateTicketStatus(), edit: useSetTicketPriority() }), { wrapper });
  await release();
  let answer = () => {};
  vi.mocked(api.patch).mockImplementationOnce(() => new Promise((yes) => { answer = () => yes({ data: ticket("a", { status: "doing", updated_at: at(3) }) }); }));
  vi.mocked(api.patch).mockImplementationOnce(() => new Promise(() => {}));
  act(() => result.current.move.mutate({ id: "a", status: "doing" }));
  await waitFor(() => expect(result.current.list.data?.[0]?.status).toBe("doing"));
  act(() => result.current.edit.mutate({ id: "a", priority: "high" as never }));
  await waitFor(() => expect(result.current.list.data?.[0]?.priority).toBe("high"));
  await act(async () => { answer(); await new Promise((r) => setTimeout(r, 0)); });
  await waitFor(() => expect(result.current.list.data?.[0]).toMatchObject({ status: "doing", priority: "high", updated_at: at(3) }));
});

it("a teammate's frame from before the save leaves the viewer's unsaved move on screen", async () => {
  let server = [ticket("a")];
  vi.mocked(api.get).mockImplementation(() => gated(() => server) as never);
  const { result } = renderHook(() => ({ list: useFetchTicketsByProject("p-1"), move: useUpdateTicketStatus() }), { wrapper });
  await release();
  vi.mocked(api.patch).mockImplementation(() => new Promise(() => {}));
  act(() => result.current.move.mutate({ id: "a", status: "doing" }));
  await waitFor(() => expect(result.current.list.data?.[0]?.status).toBe("doing"));
  server = [ticket("a", { title: "renamed", updated_at: at(3) })];
  await act(async () => { await followFrame(ticketFollower, "ticket.updated", { ticket: server[0] }, client); });
  await waitFor(() => expect(result.current.list.data?.[0]).toMatchObject({ title: "renamed", status: "doing" }));
});
