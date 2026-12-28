import { QueryClient } from "@tanstack/react-query";

import type { LinkedTicket } from "@nexul/client-core/ticketLinks";

import { getBlockersKey, getSubProgressKey, getTicketLinkSetKey } from "@/hooks/TicketLinkHooks";
import { dispatch } from "@/hooks/useLiveEvents";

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

  test.each([
    ["a column turning done refetches the sets with a ticket in it", "status.updated", "done", "progress", ["parent", "child"]],
    ["a renamed column that keeps its stage refetches nothing", "status.updated", "progress", "progress", []],
    ["a deleted column refetches the sets with a ticket in it", "status.deleted", "progress", undefined, ["parent", "child"]],
  ])("%s", (_name, topic, kind, previousKind, ids) => {
    const client = seeded({});
    client.setQueryData([getTicketLinkSetKey, "elsewhere"], { parent: null, children: [{ ...linked("other"), status: "st-2" }] });
    const payload = { status: { id: "st-1", project_id: "p-1", kind }, previous_kind: previousKind };

    expect(staleAfter(client, { topic, payload })).toEqual(ids.map((id) => `${getTicketLinkSetKey} ${id}`));
  });

  test.each([
    ["a column turning done", "status.updated", "done", "progress", [getSubProgressKey]],
    ["a deleted column", "status.deleted", "progress", undefined, [getSubProgressKey]],
    ["a renamed column that keeps its stage", "status.updated", "progress", "progress", []],
  ])("%s moves the counts of done sub-tickets only when a stage did", (_name, topic, kind, previousKind, stale) => {
    const client = new QueryClient();
    client.setQueryData([getSubProgressKey], { parent: { done: 0, total: 1 } });

    expect(staleAfter(client, { topic, payload: { status: { id: "st-1", project_id: "p-1", kind }, previous_kind: previousKind } })).toEqual(stale);
  });

  test("a sub-ticket moving refetches the links that name it, and the counts only while a parent is on show", () => {
    expect(staleAfter(seeded({}), ticketFrame("ticket.status_changed", "child"))).toEqual([`${getTicketLinkSetKey} parent`]);
    expect(staleAfter(seeded({ parent: { done: 0, total: 1 } }), ticketFrame("ticket.status_changed", "child"))).toEqual([
      `${getTicketLinkSetKey} parent`,
      getSubProgressKey,
    ]);
  });

  test("a blocker finished by a merged pull request refetches the blockers map, and a ticket that blocks nothing leaves it alone", () => {
    const client = new QueryClient();
    client.setQueryData([getBlockersKey], { blocked: [linked("blocker")] });

    expect(staleAfter(client, ticketFrame("ticket.finished", "loner"))).toEqual([]);
    expect(staleAfter(client, ticketFrame("ticket.finished", "blocker"))).toEqual([getBlockersKey]);
  });

  test.each(["ticket.merged", "ticket.unmerged"])("%s refetches the links of both tickets it names and no other", (topic) => {
    const frame = { topic, payload: { ticket_id: "child", into_id: "parent", project_id: "p-1" } };
    expect(staleAfter(seeded({}), frame).filter((k) => k.startsWith(getTicketLinkSetKey)).sort()).toEqual([`${getTicketLinkSetKey} child`, `${getTicketLinkSetKey} parent`]);
  });

  test.each(["ticket.merge_proposed", "ticket.merge_dismissed"])("%s refetches only the duplicate's links", (topic) => {
    const frame = { topic, payload: { ticket_id: "child", into_id: "parent", project_id: "p-1" } };
    expect(staleAfter(seeded({}), frame).filter((k) => k.startsWith(getTicketLinkSetKey))).toEqual([`${getTicketLinkSetKey} child`]);
  });
});
