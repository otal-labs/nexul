// @vitest-environment node
import { describe, expect, it } from "vitest";

import { deletedFilter, viewMatcher, type TicketViewFilter, type ViewTicket } from "@nexul/client-core/ticketViews";

const any: TicketViewFilter = { category_id: null, status_ids: [], labels: [], type_id: "", developers: [], unblocked: false, search: "", priorities: [] };
const ticket: ViewTicket = {
  id: "t-1", title: "Fix login", number: 12, category_id: "c-sprint", type_id: "bug", status: "st-todo", labels: ["web"],
  priority: "high", developer: "alice", developer_id: "u-alice", tester: "", tester_id: "",
};
const context = { blockedIds: new Set<string>(), currentCycleIds: new Set(["c-sprint"]) };

describe("a saved view's filter", () => {
  it.each<[string, Partial<TicketViewFilter>, Partial<ViewTicket>, boolean]>([
    ["keeps every ticket when empty", {}, {}, true],
    ["reads category '' as uncategorized", { category_id: "" }, { category_id: "" }, true],
    ["leaves a categorized ticket out of uncategorized", { category_id: "" }, {}, false],
    ["reads current as the running cycle", { category_id: "current" }, {}, true],
    ["leaves a ticket outside the running cycle out of current", { category_id: "current" }, { category_id: "c-old" }, false],
    ["keeps a ticket with any one of the labels", { labels: ["api", "web"] }, {}, true],
    ["matches a developer by user id", { developers: ["u-alice"] }, {}, true],
    ["matches no priority by ''", { priorities: [""] }, { priority: "" }, true],
    ["leaves out another priority", { priorities: ["urgent"] }, {}, false],
    ["finds a ticket by its full key", { search: " ACME-12 " }, {}, true],
    ["finds a ticket by a key whose prefix holds a digit", { search: "h2-12" }, {}, true],
    ["finds a ticket by its title", { search: "LOGIN" }, {}, true],
    ["leaves out another status", { status_ids: ["st-done"] }, {}, false],
  ])("%s", (_, filter, fields, want) => {
    expect(viewMatcher({ ...any, ...filter }, context)({ ...ticket, ...fields })).toBe(want);
  });

  it("leaves out a ticket still waiting on a blocker when unblocked is on", () => {
    const blocked = { ...context, blockedIds: new Set(["t-1"]) };
    expect(viewMatcher({ ...any, unblocked: true }, blocked)(ticket)).toBe(false);
    expect(viewMatcher(any, blocked)(ticket)).toBe(true);
  });
});

describe("a view that filters by something deleted", () => {
  const has = { categories: [{ id: "c-1" }], types: [{ id: "bug" }], columns: [{ id: "st-todo" }] };
  it.each<[string, Partial<TicketViewFilter>, ReturnType<typeof deletedFilter>]>([
    ["nothing", {}, undefined],
    ["uncategorized", { category_id: "" }, undefined],
    ["the running cycle", { category_id: "current" }, undefined],
    ["a category that is there", { category_id: "c-1" }, undefined],
    ["a category that is gone", { category_id: "c-9" }, "category"],
    ["a type that is gone", { type_id: "chore" }, "type"],
    ["one column of two gone", { status_ids: ["st-old", "st-todo"] }, undefined],
    ["every column gone", { status_ids: ["st-old"] }, "column"],
  ])("%s", (_, filter, want) => {
    expect(deletedFilter({ ...any, ...filter }, has)).toBe(want);
  });

  it("says nothing before the lists are here", () => {
    expect(deletedFilter({ ...any, category_id: "c-9" }, { categories: undefined, types: undefined, columns: undefined })).toBeUndefined();
  });
});
