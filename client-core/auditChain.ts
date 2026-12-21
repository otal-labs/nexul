// One point on the audit hash chain: a row, or the checkpoint the retention purge left.
export interface ChainLink {
  seq: number;
  hash: string;
  created_at: string;
  id?: string;
}

export interface ChainBreak {
  seq: number;
  id?: string;
  reason: "missing" | "changed" | "unknown_version";
}

// One bounded page of GET /api/audit/verify; next continues the walk, absent once it reached the head.
export interface ChainReport {
  intact: boolean;
  checked: number;
  break?: ChainBreak;
  from?: ChainLink;
  head?: ChainLink;
  next?: number;
  unchained?: number;
}

export const CHAIN_BREAK_REASONS: Record<ChainBreak["reason"], string> = {
  missing: "rows before it are missing",
  changed: "it, or the row before it, was changed",
  unknown_version: "it was hashed in a way this version does not know",
};

// The server checks a page per call; the walk follows next to the head. A later page leaves out the start and the
// unchained count, so the first page's stay.
export const walkAuditChain = async (page: (after?: number) => Promise<ChainReport>): Promise<ChainReport> => {
  const first = await page();
  let last = first;
  let checked = first.checked;
  while (last.intact && last.next) {
    last = await page(last.next);
    checked += last.checked;
  }
  return { ...first, ...last, checked };
};

// What a person copies out of Nexul; verify.py --expect checks it is still on the chain later.
export const chainHead = (link: ChainLink): string => `${link.seq}:${link.hash}`;

export const chainRows = (n: number): string => `${n.toLocaleString()} ${n === 1 ? "row" : "rows"}`;
