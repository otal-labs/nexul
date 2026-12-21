import { describe, expect, it, vi } from "vitest";

import { walkAuditChain, type ChainReport } from "@nexul/client-core/auditChain";

const at = "2026-12-10T00:00:00Z";

describe("walkAuditChain", () => {
  it("stops at the first page that breaks, without asking for the next", async () => {
    const page = vi.fn(async (): Promise<ChainReport> => ({ intact: false, checked: 2, next: 3, break: { seq: 3, reason: "missing" } }));

    const report = await walkAuditChain(page);

    expect(page).toHaveBeenCalledTimes(1);
    expect(report.break?.seq).toBe(3);
  });

  it("follows next to the head, adding up the rows and keeping the first page's start and unchained count", async () => {
    const pages: Record<number, ChainReport> = {
      0: { intact: true, checked: 1000, next: 1000, unchained: 4, from: { seq: 10, hash: "cp", created_at: at }, head: { seq: 1000, hash: "aa", created_at: at } },
      1000: { intact: true, checked: 5, head: { seq: 1005, hash: "bb", created_at: at } },
    };
    const page = vi.fn(async (after?: number) => pages[after ?? 0]!);

    const report = await walkAuditChain(page);

    expect(page.mock.calls).toEqual([[], [1000]]);
    expect(report).toMatchObject({ intact: true, checked: 1005, unchained: 4, from: { seq: 10 }, head: { seq: 1005, hash: "bb" } });
  });
});
