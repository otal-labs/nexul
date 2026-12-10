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
