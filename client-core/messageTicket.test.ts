// @vitest-environment node
import { describe, expect, test } from "vitest";

import mirrored from "@nexul/client-core/testdata/mirrored.json";

import type { ChatMessage } from "./chat";
import { linksNewTicket, messageTicketBody, messageTicketTitle, renameMessageTicket, ticketAction, ticketProjects } from "./messageTicket";

describe("messageTicketTitle", () => {
  test("a mailed message is titled from its fenced text, not the unchecked-sender note above it", () => {
    const body = "Sent by mail; nobody checked the sender.\n\n```text\nCheckout​.example.com is down\nsince noon\n```";
    expect(messageTicketTitle({ body, via: "email" })).toBe("Checkout.example.com is down");
  });

  test.each(mirrored.messageTitles)("as the server names it: $name", ({ body, want }) => {
    expect(messageTicketTitle({ body })).toBe(want);
  });
});

test("ticketProjects keeps the projects the viewer may file in, the one in view first", () => {
  const me = { role_name: "Developer", permissions: [], show_locked_actions: false, projects: [
    { project_id: "a", actions: ["tickets:write"] },
    { project_id: "b", actions: ["tickets:read"] },
    { project_id: "c", actions: ["tickets:write"] },
  ] };
  expect(ticketProjects(me, [{ id: "a" }, { id: "b" }, { id: "c" }], "c").map((p) => p.id)).toEqual(["c", "a"]);
  expect(ticketProjects(undefined, [{ id: "a" }], null)).toEqual([]);
});

const filed = (id: string, extra: Partial<ChatMessage> = {}): ChatMessage => ({
  id, conversation_id: "c1", author_id: "alice", author_kind: "user", body: id, mentions: null, created_at: "", updated_at: "", ...extra,
});

describe("ticketAction", () => {
  test.each([
    ["a ticket the viewer can read opens", { ticket_id: "t-1", ticket_title: "Login loops" }, true, "open"],
    ["a ticket the viewer can't read offers nothing, not even filing again", { ticket_id: "t-1" }, true, undefined],
    ["an unfiled message is filed", {}, true, "create"],
    ["an unfiled message where the viewer may file nowhere", {}, false, undefined],
  ])("%s", (_case, ticket, mayFile, want) => {
    expect(ticketAction(filed("m1", ticket), mayFile)).toBe(want);
  });
});

describe("linksNewTicket", () => {
  const cached = [filed("m1"), filed("m2", { ticket_id: "t-1", ticket_key: "ACME-1", ticket_title: "Login loops" })];

  test.each([
    ["a message just filed", filed("m1", { ticket_id: "t-2" }), true],
    ["an edit of a filed message", filed("m2", { ticket_id: "t-1", body: "edited" }), false],
    ["an edit of an unfiled message", filed("m1", { body: "edited" }), false],
  ])("%s", (_case, message, refetch) => {
    expect(linksNewTicket(cached, message)).toBe(refetch);
  });

  test("a thread nobody has loaded refetches nothing", () => {
    expect(linksNewTicket(undefined, filed("m1", { ticket_id: "t-2" }))).toBe(false);
  });
});

describe("messageTicketBody", () => {
  test("quotes every line of the message", () => {
    expect(messageTicketBody({ body: "Login loops\n\nSafari only\n" })).toBe("> Login loops\n> \n> Safari only");
  });
});

describe("renameMessageTicket", () => {
  const readable = filed("m1", { ticket_id: "t-1", ticket_key: "ACME-1", ticket_title: "Login loops" });
  const unreadable = filed("m2", { ticket_id: "t-1" });
  const other = filed("m3", { ticket_id: "t-2", ticket_title: "Disk full" });

  test("a deleted ticket leaves its messages unlinked, every other link as it was", () => {
    expect(renameMessageTicket([readable, unreadable, other], "t-1", undefined)).toEqual([filed("m1"), filed("m2"), other]);
  });

  test("a renamed ticket renames the links that showed its name, and names none that didn't", () => {
    expect(renameMessageTicket([readable, unreadable, other], "t-1", "Login loops on Safari")).toEqual([
      { ...readable, ticket_title: "Login loops on Safari" }, unreadable, other,
    ]);
  });

  test("a list with no message on that ticket is kept as it is", () => {
    const list = [other];
    expect(renameMessageTicket(list, "t-1", "x")).toBe(list);
  });
});
