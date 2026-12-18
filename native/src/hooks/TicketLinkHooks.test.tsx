import { QueryClient } from "@tanstack/react-query";

import { getSubProgressKey, getTicketLinkSetKey } from "@/hooks/TicketLinkHooks";
import { dispatch } from "@/hooks/useLiveEvents";
import type { LinkedTicket } from "@/models/TicketLink";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const linked = (id: string): LinkedTicket => ({ id, project_id: "p-1", prefix: "ACME", number: 1, title: id, status: "st-1", done: false, finished: false });
const ticketFrame = (topic: string, id: string) => ({ topic, payload: { ticket: { id, project_id: "p-1", updated_at: "2026-12-18T10:00:00Z" } } });
const linkFrame = (topic: string, kind: string) => ({ topic, payload: { link: { ticket_id: "child", kind, target_id: "parent", created_at: "" } } });

// Which cached entries a frame marks stale: the dispatcher reaches them only through each query's refreshes.
const staleAfter = (client: QueryClient, frame: { topic: string; payload: unknown }) => {
  dispatch(client)(frame as never);
  return client
    .getQueryCache()
    .getAll()
    .filter((q) => q.state.isInvalidated)
    .map((q) => q.queryKey.join(" "));
};

const seeded = (subProgress: object) => {
  const client = new QueryClient();
  client.setQueryData([getTicketLinkSetKey, "parent"], { parent: null, children: [linked("child")] });
  client.setQueryData([getTicketLinkSetKey, "child"], { parent: linked("parent"), children: [] });
  client.setQueryData([getTicketLinkSetKey, "loner"], { parent: null, children: [] });
  client.setQueryData([getSubProgressKey], subProgress);
  return client;
};

describe("sub-ticket live frames", () => {
  test("a blocker link leaves the board's counts alone; a parent link refetches them and both ends' links", () => {
    expect(staleAfter(seeded({}), linkFrame("ticket.link_created", "blocked_by"))).toEqual([`${getTicketLinkSetKey} parent`, `${getTicketLinkSetKey} child`]);
    expect(staleAfter(seeded({}), linkFrame("ticket.link_deleted", "parent"))).toEqual([
      `${getTicketLinkSetKey} parent`,
      `${getTicketLinkSetKey} child`,
      getSubProgressKey,
    ]);
  });

  test("a sub-ticket moving refetches the links that name it, and the counts only while a parent is on show", () => {
    expect(staleAfter(seeded({}), ticketFrame("ticket.status_changed", "child"))).toEqual([`${getTicketLinkSetKey} parent`]);
    expect(staleAfter(seeded({ parent: { done: 0, total: 1 } }), ticketFrame("ticket.status_changed", "child"))).toEqual([
      `${getTicketLinkSetKey} parent`,
      getSubProgressKey,
    ]);
  });
});
