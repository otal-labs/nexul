// @vitest-environment node
import { describe, expect, it } from "vitest";

import { codeOwnersCounts, ruleOwnerLabel, type CodeOwnersFile } from "@nexul/client-core/stackOwnership";

const file = (lines: number, skipped?: number): CodeOwnersFile => ({
  repository: "acme/shop",
  found: true,
  lines: Array.from({ length: lines }, (_, i) => ({ line: i + 1, pattern: "*", owners: [] })),
  mapped: {},
  unmapped: [],
  ...(skipped !== undefined && { skipped }),
});

describe("codeOwnersCounts", () => {
  it("reads one rule and one skipped line in the singular", () => {
    expect(codeOwnersCounts(file(1, 1))).toBe("1 rule, 1 line skipped for their syntax");
  });

  it("reads several in the plural and leaves out skipped lines when there are none", () => {
    expect(codeOwnersCounts(file(3, 2))).toBe("3 rules, 2 lines skipped for their syntax");
    expect(codeOwnersCounts(file(0))).toBe("0 rules");
  });
});

describe("ruleOwnerLabel", () => {
  const roles = [{ id: "r-1", name: "Web team", on_now: "alice" }, { id: "r-2", name: "Night shift", on_now: "" }];
  it.each([
    [{ owner: "bob" }, "bob"],
    [{ role: "r-1" }, "Web team (alice this week)"],
    [{ role: "r-2" }, "Night shift (nobody on its rota)"],
    [{ role: "r-gone" }, "a role that no longer exists"],
    [{}, "an account no longer active"],
  ])("reads %o as %s", (rule, label) => {
    expect(ruleOwnerLabel(rule, roles)).toBe(label);
  });
});
