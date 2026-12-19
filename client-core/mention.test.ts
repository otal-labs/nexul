// @vitest-environment node
import { describe, expect, it } from "vitest";

import { findPlayTrigger, mentionChipText, type MentionChipData } from "@nexul/client-core/mention";

const chip: MentionChipData = {
  type: "ticket",
  id: "t-1",
  title: "Fix login redirect loop",
  status_label: "In progress",
  can_open: true,
  project_prefix: "ERF",
  project_number: 1,
  type_label: "bug",
  developer_label: "Sam",
  due_label: "Aug 30",
};

describe("mentionChipText", () => {
  it("separates fields that only whitespace divides with a middle dot", () => {
    const text = mentionChipText("ticket", "{ticket.Project} {ticket.Ticket} {ticket.Status} {ticket.Type} {ticket.Developer} {ticket.Due}", chip, "", "t-1");
    expect(text).toBe("ERF-1 · Fix login redirect loop · In progress · bug · Sam · Aug 30");
  });

  it("keeps the text the format puts between fields", () => {
    expect(mentionChipText("ticket", "{ticket.Project}: {ticket.Ticket} ({ticket.Status})", chip, "", "t-1")).toBe("ERF-1: Fix login redirect loop (In progress)");
  });

  it("drops an empty field with its dot, so no dot stands alone", () => {
    const unassigned = { ...chip, developer_label: "" };
    expect(mentionChipText("ticket", "{ticket.Ticket} {ticket.Developer} {ticket.Due}", unassigned, "", "t-1")).toBe("Fix login redirect loop · Aug 30");
  });

  it("leaves a field it does not know as typed", () => {
    expect(mentionChipText("ticket", "{ticket.Ticket} {ticket.Owner}", chip, "", "t-1")).toBe("Fix login redirect loop · {ticket.Owner}");
  });

  it("falls back to the default format and the stored label while unresolved", () => {
    expect(mentionChipText("ticket", "", undefined, "Old title", "t-1")).toBe("Old title");
  });

  it("names a reference that resolved to nothing and was stored with no label by its kind, never as its id or blank", () => {
    expect(mentionChipText("ticket", "", undefined, "", "t-1")).toBe("Private ticket");
    expect(mentionChipText("doc", "", undefined, "d-1", "d-1")).toBe("Private doc");
  });

  it("shows a doc's title whatever the format", () => {
    expect(mentionChipText("doc", "{ticket.Project}", { ...chip, type: "doc", title: "Runbook" }, "", "d-1")).toBe("Runbook");
  });
});

describe("findPlayTrigger", () => {
  it.each([
    ["@Agent ", { start: 7, query: "" }],
    ["please @agent fix wi", { start: 14, query: "fix wi" }],
    ["@Agent", undefined],
    ["mail@agent fix", undefined],
    ["@Agent fix\nmore", undefined],
  ])("%j", (text, trigger) => {
    expect(findPlayTrigger(text)).toEqual(trigger);
  });
});
