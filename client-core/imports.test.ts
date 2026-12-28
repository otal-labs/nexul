import { describe, expect, test } from "vitest";

import { importConfirmLabel, importFound, importOutcome, upsertImport, PHONE_IMPORT_SOURCES, type Import, type ImportReport } from "@nexul/client-core/imports";

const report = (over: Partial<ImportReport>): ImportReport => ({
  tickets: 0, comments: 0, docs: 0, people: [], statuses: [], skipped: 0, files_copied: 0, files_linked: 0, unsupported: 0, relations_skipped: 0, failures: [], ...over,
});
const anImport = (total: number, over: Partial<ImportReport>): Import => ({
  id: "i-1", workspace_id: "ws-1", project_id: "p-1", source: "jira", from: "", state: "ready", created_by: "u-1", total, done: 0, failed: 0,
  report: report(over), created_at: "", updated_at: "",
});

describe("upsertImport", () => {
  const at = (state: Import["state"], done: number, updated_at = "2026-12-21T10:00:05Z"): Import => ({ ...anImport(40, {}), state, done, updated_at });

  test.each<[string, Import, Import, "cached" | "arriving"]>([
    ["the confirm's response after the first progress frame is dropped", at("importing", 20), at("importing", 0), "cached"],
    ["an ended import is never put back to importing", at("cancelled", 20), at("importing", 40), "cached"],
    // The response's time is cut to the second, so it reads as older than the frame it followed.
    ["a cancel after a progress frame of the same second is kept", at("importing", 20, "2026-12-21T10:00:05.7Z"), at("cancelled", 20), "arriving"],
    ["further progress is kept", at("importing", 20), at("importing", 30), "arriving"],
  ])("%s", (_case, cached, arriving, kept) => {
    expect(upsertImport([cached], arriving)).toEqual([kept === "cached" ? cached : arriving]);
  });
});

describe("imports", () => {
  test("the confirm button names what the scan found, singular for one", () => {
    expect(importConfirmLabel(anImport(1, { tickets: 1 }))).toBe("Import 1 ticket");
    expect(importConfirmLabel(anImport(3, { docs: 3 }))).toBe("Import 3 docs");
    expect(importConfirmLabel(anImport(9, { messages: 9 }))).toBe("Import 9 messages");
  });

  test("a scan's line counts docs when it found docs, else tickets, comments and archived", () => {
    expect(importFound(report({ docs: 2, tickets: 5, relations_skipped: 1 }))).toBe("2 docs · 1 link with no counterpart, skipped");
    expect(importFound(report({ tickets: 40, comments: 3, archived: 2 }))).toBe("40 tickets · 3 comments · 2 archived, not imported");
    expect(importFound(report({ tickets: 40, comments: 1 }))).toBe("40 tickets · 1 comment");
    expect(importFound(report({ tickets: 1 }))).toBe("1 ticket");
    expect(importFound(report({ messages: 1, channels: 1, authors: 1 }))).toBe("1 channel · 1 message · 1 author");
  });

  test("an ended import's error outranks its counts", () => {
    expect(importOutcome({ ...anImport(4, { error: "Jira refused the token." }), done: 1 })).toBe("Jira refused the token.");
    expect(importOutcome({ ...anImport(4, { skipped: 2 }), done: 2 })).toBe("2 of 4 in, 2 already here");
    expect(importOutcome({ ...anImport(4, { shortened: 1 }), done: 4 })).toBe("4 of 4 in, 1 shortened to fit");
  });

  test("the phone offers every source but an export upload", () => {
    expect(PHONE_IMPORT_SOURCES.length).toBeGreaterThan(0);
    expect(PHONE_IMPORT_SOURCES.filter((s) => s.asks === "file")).toEqual([]);
  });
});
