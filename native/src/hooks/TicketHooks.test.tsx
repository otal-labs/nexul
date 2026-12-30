import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { dropCard, type Row } from "@nexul/client-core/testing/liveWorld";
import { TicketRole } from "@nexul/client-core/ticketPeople";

import { api } from "@/api/client";
import { useReleaseTicketClaim, useSetTicketPerson, useUpdateTicketStatus } from "@/hooks/TicketChangeHooks";
import { getTicketKey, getTicketsByProjectKey, useTickTicketTask } from "@/hooks/TicketHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import type { Ticket } from "@/models/Ticket";

jest.mock("@/api/client", () => ({ api: { patch: jest.fn(), delete: jest.fn() } }));

const patch = jest.mocked(api.patch);
const remove = jest.mocked(api.delete);

const withClient = (client: QueryClient) => {
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return Wrapper;
};

// The ticket screen caches a ticket by its id, or by its key when a chat link opened it; a change must reach both.
describe("ticket mutations", () => {
  const listed = (over: object) => ({ id: "t-1", project_id: "p-1", title: "Fix", body: "", status: "st-1", updated_at: "2026-11-25T10:00:00Z", ...over });
  const answer = { ...listed({ status: "st-2", developer: "lena", updated_at: "2026-11-25T10:01:00Z" }), body: "full body" };
  beforeEach(() => patch.mockReset().mockResolvedValue(answer));

  test.each([
    [
      "moving a ticket",
      "/api/tickets/t-1/status",
      [15_000],
      () => {
        const { mutateAsync } = useUpdateTicketStatus();
        return () => mutateAsync({ id: "t-1", status: "st-2" });
      },
    ],
    [
      "assigning a ticket",
      "/api/tickets/t-1/developer",
      [15_000],
      () => {
        const { mutateAsync } = useSetTicketPerson();
        return () => mutateAsync({ id: "t-1", role: TicketRole.Developer, login: "lena" });
      },
    ],
  ] as const)("%s writes the server's copy into the board and that ticket however it was opened, refetching nothing", async (_, path, deadline, useRun) => {
    const client = new QueryClient();
    const other = listed({ id: "t-2" });
    client.setQueryData([getTicketsByProjectKey, "p-1"], [listed({}), other]);
    client.setQueryData([getTicketKey, "t-1", ""], listed({ body: "old body" }));
    client.setQueryData([getTicketKey, "WEB-12", "acme"], listed({ body: "old body" }));
    client.setQueryData([getTicketKey, "t-2", ""], other);
    const invalidate = jest.spyOn(client, "invalidateQueries");
    const { result } = await renderHook(useRun, { wrapper: withClient(client) });

    await act(async () => {
      await result.current();
    });

    expect(patch).toHaveBeenCalledWith(path, expect.any(Object), ...deadline);
    expect(client.getQueryData([getTicketsByProjectKey, "p-1"])).toEqual([{ ...answer, body: "" }, other]);
    expect(client.getQueryData([getTicketKey, "t-1", ""])).toEqual(answer);
    expect(client.getQueryData([getTicketKey, "WEB-12", "acme"])).toEqual(answer);
    expect(client.getQueryData([getTicketKey, "t-2", ""])).toBe(other);
    expect(invalidate).not.toHaveBeenCalled();
  });
});

// The server leaves claim out once nobody holds it, so the screen must drop the one it showed rather than merge past it.
test("releasing a claim clears it from the open ticket and the board", async () => {
  const client = new QueryClient();
  const released = { id: "t-1", project_id: "p-1", title: "Fix", body: "body", status: "st-1", updated_at: "2026-11-25T10:01:00Z" };
  const claimed = { ...released, updated_at: "2026-11-25T10:00:00Z", claim: { by: "alice" } };
  remove.mockResolvedValue(released);
  client.setQueryData([getTicketsByProjectKey, "p-1"], [{ ...claimed, body: "" }]);
  client.setQueryData([getTicketKey, "t-1", ""], claimed);
  const { result } = await renderHook(() => useReleaseTicketClaim(), { wrapper: withClient(client) });

  await act(async () => {
    await result.current.mutateAsync({ id: "t-1" });
  });

  expect(remove).toHaveBeenCalledWith("/api/tickets/t-1/claim", 15_000);
  expect(client.getQueryData<{ claim?: unknown }>([getTicketKey, "t-1", ""])?.claim).toBeUndefined();
  expect(client.getQueryData<{ claim?: unknown }[]>([getTicketsByProjectKey, "p-1"])?.[0]?.claim).toBeUndefined();
});

describe("claim and merge frames", () => {
  const held = { id: "t-1", project_id: "p-1", title: "Fix", body: "body", status: "st-1", updated_at: "2026-12-21T09:00:00Z" } as Ticket;
  const seeded = (ticket: Ticket) => {
    const client = new QueryClient();
    client.setQueryData([getTicketsByProjectKey, "p-1"], [{ ...ticket, body: "" }]);
    client.setQueryData([getTicketKey, "t-1", ""], ticket);
    return client;
  };

  test.each([
    ["ticket.claimed", held, { by: "alice", until: "2026-12-21T10:00:00Z" }],
    ["ticket.claim_expired", { ...held, claim: { by: "alice", until: "2026-12-21T10:00:00Z" } }, { by: "alice" }],
  ])("%s takes the claim into the open ticket and the board", (topic, before, claim) => {
    const client = seeded(before);

    dispatch(client)({ topic, type: "event", payload: { ticket: { ...held, updated_at: "2026-12-21T10:00:01Z", claim } } });

    expect(client.getQueryData<Ticket>([getTicketKey, "t-1", ""])?.claim).toEqual(claim);
    expect(client.getQueryData<Ticket[]>([getTicketsByProjectKey, "p-1"])?.[0]?.claim).toEqual(claim);
  });

  test("ticket.merged refetches the duplicate, the ticket it went into, and the project's board", () => {
    const client = seeded(held);
    client.setQueryData([getTicketKey, "t-2", ""], { ...held, id: "t-2" });

    dispatch(client)({ topic: "ticket.merged", type: "event", payload: { ticket_id: "t-1", into_id: "t-2", project_id: "p-1" } });

    for (const key of [[getTicketKey, "t-1", ""], [getTicketKey, "t-2", ""], [getTicketsByProjectKey, "p-1"]]) {
      expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    }
  });
});

// The refetch after a refusal can fail too (offline), so the box goes back at once rather than waiting on it.
test("a refused tick puts the shown body back at once", async () => {
  const client = new QueryClient();
  const ticket = { id: "t-1", project_id: "p-1", title: "Fix", body: "- [ ] Tests added", status: "st-1", updated_at: "2026-12-21T09:00:00Z" } as Ticket;
  client.setQueryData([getTicketKey, "t-1", ""], ticket);
  patch.mockRejectedValueOnce(new Error("offline"));
  const { result } = await renderHook(() => useTickTicketTask(), { wrapper: withClient(client) });

  await act(async () => {
    await result.current.mutateAsync({ ticket, body: "- [x] Tests added" }).catch(() => undefined);
  });

  expect(client.getQueryData<Ticket>([getTicketKey, "t-1", ""])?.body).toBe("- [ ] Tests added");
});

test("a ticket someone files during a move's refetch is on the board once the move settles", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const row = (id: string, status = "st-1") => ({ id, project_id: "p-1", title: id, status, updated_at: "2026-11-25T10:00:00Z" }) as Ticket;
  let board = [row("t-1")];
  const answers: (() => void)[] = [];
  const queryFn = () => {
    const read = board;
    return new Promise<Ticket[]>((resolve) => void answers.push(() => resolve(read)));
  };
  const observer = new QueryObserver(client, { queryKey: [getTicketsByProjectKey, "p-1"], queryFn });
  const close = observer.subscribe(() => undefined);
  const settle = () => act(async () => { while (answers.length > 0) { answers.shift()?.(); await new Promise((r) => setImmediate(r)); } });
  await settle();
  board = [row("t-1"), row("t-2")];
  void client.invalidateQueries();
  patch.mockReset().mockImplementation(async () => {
    board = [row("t-1", "st-2"), row("t-2")];
    return board[0];
  });
  const { result } = await renderHook(() => useUpdateTicketStatus(), { wrapper: withClient(client) });
  await act(async () => void (await result.current.mutateAsync({ id: "t-1", status: "st-2" })));
  await settle();
  expect(observer.getCurrentResult().data).toEqual(board);
  close();
  client.clear();
});

test("somebody's drag moves the cards on the board with no read, and one after a missed frame reads it once", async () => {
  const at = "2026-10-01T10:00:00Z";
  let rows: Row[] = ["t-1", "t-2", "t-3"].map((id, position) => ({
    id, title: id, status: "todo", category_id: "", project_id: "p-1", doc_id: "", position, revision: 1, updated_at: at,
  }));
  const drag = (id: string, before_id: string) => {
    const dropped = dropCard(rows, rows.find((t) => t.id === id) as Row, { before_id }, at);
    rows = dropped.rows;
    return { topic: "ticket.position_changed", type: "event", payload: dropped.move };
  };
  const client = new QueryClient();
  const key = [getTicketsByProjectKey, "p-1"];
  client.setQueryData(key, rows);
  const read = jest.fn(async () => rows);
  const close = new QueryObserver(client, { queryKey: key, queryFn: read, staleTime: Infinity }).subscribe(() => undefined);
  jest.useFakeTimers();
  dispatch(client)(drag("t-3", "t-1"));
  await jest.advanceTimersByTimeAsync(1000);
  expect(client.getQueryData(key)).toEqual(rows);
  expect(read).not.toHaveBeenCalled();
  drag("t-2", "t-3");
  dispatch(client)(drag("t-1", "t-3"));
  await jest.advanceTimersByTimeAsync(1000);
  expect(client.getQueryData(key)).toEqual(rows);
  expect(read).toHaveBeenCalledTimes(1);
  jest.useRealTimers();
  close();
});

test("a save's answer from before a drag leaves the ticket where the drag put it", () => {
  const client = new QueryClient();
  const held = { id: "t-1", project_id: "p-1", title: "Fix", status: "todo", position: 4, revision: 1, updated_at: "2026-10-01T10:00:00Z" };
  client.setQueryData([getTicketsByProjectKey, "p-1"], [held]);
  dispatch(client)({ topic: "ticket.updated", type: "event", payload: { ticket: { ...held, title: "Renamed", position: 3, revision: 2 } } });
  expect(client.getQueryData([getTicketsByProjectKey, "p-1"])).toMatchObject([{ title: "Renamed", position: 4 }]);
});

test("a ticket that left its column and came back stands where it came back to", () => {
  const client = new QueryClient();
  const held = { id: "t-1", project_id: "p-1", title: "Fix", status: "todo", position: 0, revision: 1, updated_at: "2026-10-01T10:00:00Z" };
  client.setQueryData([getTicketsByProjectKey, "p-1"], [held]);
  dispatch(client)({ topic: "ticket.updated", type: "event", payload: { ticket: { ...held, position: 3, revision: 4 } } });
  expect(client.getQueryData([getTicketsByProjectKey, "p-1"])).toMatchObject([{ position: 3 }]);
});
