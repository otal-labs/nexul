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

describe("walkAuditChain while it runs", () => {
  const pages: Record<number, ChainReport> = {
    0: { intact: true, checked: 1000, next: 1000 },
    1000: { intact: true, checked: 1000, next: 2000 },
    2000: { intact: true, checked: 3, head: { seq: 2003, hash: "cc", created_at: at } },
  };

  it("asks for no further page once its signal is aborted", async () => {
    const stop = new AbortController();
    const page = vi.fn(async (after?: number) => {
      if (after === 1000) stop.abort();
      return pages[after ?? 0]!;
    });

    await expect(walkAuditChain(page, { signal: stop.signal })).rejects.toMatchObject({ name: "AbortError" });
    expect(page.mock.calls).toEqual([[], [1000]]);
  });

  it("walks past the first page with React Native's signal, which knows only whether it was aborted", async () => {
    const signal = { aborted: false } as AbortSignal;

    await expect(walkAuditChain(async (after?: number) => pages[after ?? 0]!, { signal })).resolves.toMatchObject({ intact: true, checked: 2003 });
  });

  it("reports the running row count after each page", async () => {
    const seen: number[] = [];

    await walkAuditChain(async (after?: number) => pages[after ?? 0]!, { onPage: (n) => seen.push(n) });

    expect(seen).toEqual([1000, 2000, 2003]);
  });
});
