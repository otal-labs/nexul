// @vitest-environment node
import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";

import { ticketChanged, ticketCreated, ticketRemoved } from "@/hooks/TicketCache";
import { ticketFollower } from "@/hooks/TicketHooks";
import type { Ticket, TicketRow, TicketRowPage } from "@/models/Ticket";
import { followFrame } from "@/test/followFrame";

const ticket = {
  id: "t-1",
  project_id: "p-1",
  doc_id: "doc-1",
  title: "Login times out",
  status: "open",
  updated_at: "2026-10-01T10:00:00Z",
} as Ticket;

const seeded = () => {
  const client = new QueryClient();
  client.setQueryData(["getTicket", ticket.id], ticket);
  client.setQueryData(["getTicketsByDoc", "doc-1"], [ticket]);
  client.setQueryData(["getTicketsByDoc", "doc-2"], []);
  client.setQueryData(["getTicketsByProject", "p-1"], [ticket]);
  return client;
};

const stale = (client: QueryClient, key: unknown[]) => client.getQueryState(key)?.isInvalidated;

describe("the ticket cache", () => {
  it("moves a ticket whose source doc changed out of the old doc's list, and refetches the new doc's", async () => {
    const client = seeded();
    await ticketChanged(client, { ...ticket, doc_id: "doc-2", updated_at: "2026-10-01T10:00:05Z" });
    expect(client.getQueryData(["getTicketsByDoc", "doc-1"])).toEqual([]);
    expect(stale(client, ["getTicketsByDoc", "doc-2"])).toBe(true);
    expect(client.getQueryData<Ticket>(["getTicket", ticket.id])?.doc_id).toBe("doc-2");
  });

  it("keeps the newer copy when a frame from before the viewer's own save arrives after it", async () => {
    const client = seeded();
    await ticketChanged(client, { ...ticket, title: "Saved last", updated_at: "2026-10-01T10:00:09Z" });
    await ticketChanged(client, { ...ticket, title: "Saved first", updated_at: "2026-10-01T10:00:05Z" });
    expect(client.getQueryData<Ticket>(["getTicket", ticket.id])?.title).toBe("Saved last");
    expect(client.getQueryData<Ticket[]>(["getTicketsByProject", "p-1"])?.[0]?.title).toBe("Saved last");
  });

  it("refetches the board's blockers when a ticket finishes, since a merged blocker no longer holds anything up", async () => {
    const client = seeded();
    client.setQueryData(["getBlockers"], {});
    await ticketChanged(client, { ...ticket, title: "Login times out", updated_at: "2026-10-01T10:00:05Z" });
    expect(stale(client, ["getBlockers"])).toBe(false);
    await ticketChanged(client, { ...ticket, finished_at: "2026-10-01T10:00:09Z", updated_at: "2026-10-01T10:00:09Z" });
    expect(stale(client, ["getBlockers"])).toBe(true);
  });

  // Whatever read the change first, each view naming the ticket is judged by the copy it shows itself.
  const linked = { id: "t-1", project_id: "p-1", prefix: "ACM", number: 1, title: "Login times out", status: "open", done: false, finished: false };
  const naming = () => {
    const client = seeded();
    client.setQueryData(["getTicketLinkSet", "t-2"], { found_in: null, bugs_found: [], blocked_by: [linked], blocks: [], parent: null, children: [] });
    client.setQueryData(["getTicketLinkSet", "t-3"], { found_in: null, bugs_found: [], blocked_by: [], blocks: [], parent: null, children: [] });
    client.setQueryData(["getBlockers"], { "t-2": [linked] });
    client.setQueryData(["getSubProgress"], { "t-9": { done: 0, total: 1 } });
    return client;
  };
  const views = [["getTicketLinkSet", "t-2"], ["getBlockers"], ["getSubProgress"], ["getTicketLinkSet", "t-3"]];

  it.each([
    ["a move", "ticket.status_changed", { status: "done" }, [true, true, true, false]],
    ["a merged pull request", "ticket.finished", { finished_at: "2026-10-01T10:00:05Z" }, [true, true, true, false]],
    ["a new title", "ticket.updated", { title: "Login hangs" }, [true, true, false, false]],
    ["an edit they do not show", "ticket.updated", { body: "second draft" }, [false, false, false, false]],
  ])("rereads the links and blockers that show a ticket from before %s, though the board has it already", async (_, topic, change, behind) => {
    const client = naming();
    const changed = { ...ticket, ...change, updated_at: "2026-10-01T10:00:05Z" };
    client.setQueryData(["getTicketsByProject", "p-1"], [changed]);
    client.setQueryData(["getTicket", ticket.id], changed);
    await followFrame(ticketFollower, topic, { ticket: changed }, client);
    expect(views.map((key) => stale(client, key))).toEqual(behind);
  });

  it("rereads the blockers for a move whose frame trails a newer edit", async () => {
    const client = naming();
    const moved = { ...ticket, status: "done", updated_at: "2026-10-01T10:00:05Z" };
    client.setQueryData(["getTicket", ticket.id], { ...moved, title: "Login hangs", updated_at: "2026-10-01T10:00:09Z" });
    await followFrame(ticketFollower, "ticket.status_changed", { ticket: moved }, client);
    expect(views.map((key) => stale(client, key))).toEqual([true, true, true, false]);
  });

  it("refetches the lists a new ticket belongs to and leaves the others alone", async () => {
    const client = seeded();
    await ticketCreated(client, { ...ticket, id: "t-2", doc_id: "doc-2" });
    expect(stale(client, ["getTicketsByDoc", "doc-2"])).toBe(true);
    expect(stale(client, ["getTicketsByProject", "p-1"])).toBe(true);
    expect(stale(client, ["getTicketsByDoc", "doc-1"])).toBe(false);
  });

  it("keeps the place a drag gave a ticket when a save's answer from before it comes later", async () => {
    const client = seeded();
    const places = [["getTicketsByProject", "p-1"], ["getTicketsByDoc", "doc-1"]];
    for (const key of places) client.setQueryData(key, [{ ...ticket, position: 4, revision: 1 }]);
    client.setQueryData(["getTicket", ticket.id], { ...ticket, position: 4, revision: 1 });
    await ticketChanged(client, { ...ticket, title: "Renamed", position: 3, revision: 2 });
    for (const key of places) expect(client.getQueryData(key)).toMatchObject([{ title: "Renamed", position: 4 }]);
    expect(client.getQueryData(["getTicket", ticket.id])).toMatchObject({ title: "Renamed", position: 4 });
  });

  it("puts a ticket that left its column and came back where it came back to", async () => {
    const client = new QueryClient();
    client.setQueryData(["getTicketsByProject", "p-1"], [{ ...ticket, position: 0, revision: 1 }]);
    await ticketChanged(client, { ...ticket, position: 3, revision: 3 });
    expect(client.getQueryData(["getTicketsByProject", "p-1"])).toMatchObject([{ position: 3 }]);
  });

  it("drops a deleted ticket from every list and sends its open page to not found", async () => {
    const client = seeded();
    await ticketRemoved(client, ticket.id);
    for (const key of [["getTicketsByDoc", "doc-1"], ["getTicketsByProject", "p-1"]]) expect(client.getQueryData(key)).toEqual([]);
    expect(stale(client, ["getTicket", ticket.id])).toBe(true);
  });
});

describe("the home's rows", () => {
  const statuses = [
    { id: "st-doing", name: "Doing", position: 0, kind: "progress", icon: "", created_at: "", updated_at: "" },
    { id: "st-done", name: "Done", position: 1, kind: "done", icon: "", created_at: "", updated_at: "" },
  ];
  const mine = (id: string, updated_at: string, overrides: Partial<Ticket> = {}) =>
    ({ id, project_id: "p-1", number: 1, title: id, status: "st-doing", developer: "sam", developer_id: "u-sam", tester: "", tester_id: "", updated_at, ...overrides }) as Ticket;
  const row = ({ id, project_id, number, title, status, updated_at }: Ticket): TicketRow => ({ id, project_id, number, title, status, updated_at });
  const onYou = (...tickets: Ticket[]): TicketRowPage => ({ items: tickets.map(row), total: tickets.length });
  const home = (page: TicketRowPage) => {
    const client = new QueryClient();
    client.setQueryData(["getMe"], { user: { id: "u-sam", login: "sam" } });
    client.setQueryData(["getProjectStatuses", "p-1"], statuses);
    client.setQueryData(["getTicketsOnYou", "p-1"], page);
    client.setQueryData(["getTicketRows", "p-1", ["t-1"]], [row(mine("t-1", "2026-10-01T10:00:00Z"))]);
    return client;
  };
  const newer = mine("t-1", "2026-10-01T10:00:00Z");
  const older = mine("t-2", "2026-10-01T09:00:00Z");

  it("patches a row that stays on the viewer in its place, here and in the rows named", async () => {
    const client = home(onYou(newer, older));
    await ticketChanged(client, { ...newer, title: "Renamed", updated_at: "2026-10-01T10:00:05Z" });
    expect(client.getQueryData<TicketRowPage>(["getTicketsOnYou", "p-1"])?.items[0]?.title).toBe("Renamed");
    expect(client.getQueryData<TicketRow[]>(["getTicketRows", "p-1", ["t-1"]])?.[0]?.title).toBe("Renamed");
    expect(stale(client, ["getTicketsOnYou", "p-1"])).toBe(false);
  });

  it("refetches for the server's order when a change moves a row up", async () => {
    const client = home(onYou(newer, older));
    await ticketChanged(client, { ...older, updated_at: "2026-10-01T11:00:00Z" });
    expect(stale(client, ["getTicketsOnYou", "p-1"])).toBe(true);
  });

  it("refetches when a ticket leaves the viewer, by finishing or passing to someone else, or joins them", async () => {
    for (const change of [{ ...newer, status: "st-done" }, { ...newer, developer: "lena", developer_id: "u-lena" }, mine("t-3", "2026-10-01T08:00:00Z")]) {
      const client = home(onYou(newer, older));
      await ticketChanged(client, { ...change, updated_at: "2026-10-01T10:00:05Z" });
      expect(stale(client, ["getTicketsOnYou", "p-1"])).toBe(true);
    }
  });

  it("reads nothing for a ticket that is not on the viewer and never was", async () => {
    for (const change of [mine("t-3", "2026-10-01T08:00:00Z", { developer: "lena", developer_id: "u-lena" }), mine("t-4", "2026-10-01T08:00:00Z", { project_id: "p-2" })]) {
      const client = home(onYou(newer, older));
      await ticketChanged(client, change);
      await ticketCreated(client, { ...change, id: "t-5" });
      expect(stale(client, ["getTicketsOnYou", "p-1"])).toBe(false);
    }
  });

  it("drops a deleted ticket's named row and refetches the page on the viewer that held it", async () => {
    const client = home(onYou(newer, older));
    await ticketRemoved(client, "t-1");
    expect(client.getQueryData(["getTicketRows", "p-1", ["t-1"]])).toEqual([]);
    expect(stale(client, ["getTicketsOnYou", "p-1"])).toBe(true);
  });
});
