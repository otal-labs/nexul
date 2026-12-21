// @vitest-environment node
import { describe, expect, it } from "vitest";

import { codeOwnersCounts, type CodeOwnersFile } from "@nexul/client-core/stackOwnership";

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
