// @vitest-environment node
import { describe, expect, it } from "vitest";

import type { Person } from "@nexul/client-core/person";
import { findTicketPerson, namesAccount, ticketDeveloper, ticketTester } from "@nexul/client-core/ticketPeople";

const oscar: Person = { user_id: "u-oscar", login: "Oscar97", display_name: "Oscar", avatar_url: "/api/people/u-oscar/avatar" };
const lena: Person = { user_id: "u-lena", login: "lena", display_name: "", avatar_url: "" };

describe("a ticket's people", () => {
  it("match by user id, and by login for someone who has not signed in", () => {
    const ticket = { developer: "Oscar97", developer_id: "u-oscar", tester: "sam", tester_id: "" };
    expect(ticketDeveloper(ticket)).toEqual({ key: "u-oscar", login: "Oscar97" });
    expect(ticketTester(ticket)).toEqual({ key: "sam", login: "sam" });
  });

  it("match by login when the server sends no ids", () => {
    expect(ticketDeveloper({ developer: "lena", tester: "" })).toEqual({ key: "lena", login: "lena" });
  });

  it.each([
    ["by id", { key: "u-oscar", login: "oscar97" }, true],
    ["by login from a server without ids", { key: "Oscar97", login: "Oscar97" }, true],
    ["not someone else", { key: "u-lena", login: "lena" }, false],
    ["not nobody", { key: "", login: "" }, false],
  ])("name the account %s", (_, ref, want) => {
    expect(namesAccount(ref, { id: "u-oscar", login: "Oscar97" })).toBe(want);
  });

  it.each([
    ["by id, whatever login the ticket carries", { key: "u-oscar", login: "oscar97" }, oscar],
    ["by login from a server without ids", { key: "lena", login: "lena" }, lena],
    ["as the ticket's login when the directory has nobody", { key: "u-gone", login: "gone" }, { user_id: "gone", login: "gone", display_name: "", avatar_url: "" }],
  ])("are found %s", (_, ref, want) => {
    expect(findTicketPerson([oscar, lena], ref)).toEqual(want);
  });
});
