// @vitest-environment node
import { describe, expect, test } from "vitest";

import { messageTicketTitle, ticketProjects } from "./messageTicket";

describe("messageTicketTitle", () => {
  test("a mailed message is titled from its fenced text, not the unchecked-sender note above it", () => {
    const body = "Sent by mail; nobody checked the sender.\n\n```text\nCheckout​.example.com is down\nsince noon\n```";
    expect(messageTicketTitle({ body, via: "email" })).toBe("Checkout.example.com is down");
  });

  test("the first line, cut to 80 characters", () => {
    expect(messageTicketTitle({ body: `  ${"x".repeat(90)}\nmore` })).toBe("x".repeat(80));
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
