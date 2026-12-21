export const ExportState = {
  Queued: "queued",
  Completed: "completed",
  Failed: "failed",
  Expired: "expired",
} as const;

export type ExportState = (typeof ExportState)[keyof typeof ExportState];

// What one project export's zip holds.
export interface ExportCounts {
  tickets: number;
  comments: number;
  docs: number;
  files: number;
}

// One export of one project; download_url is set only for its creator while the file is still there.
export interface Export {
  id: string;
  workspace_id: string;
  project_id: string;
  state: ExportState;
  created_by: string;
  counts: ExportCounts;
  size: number;
  error?: string;
  created_at: string;
  updated_at: string;
  expires_at?: string;
  download_url?: string;
}

export type ExportTone = "info" | "success" | "destructive" | "muted";

export const exportTone: Record<ExportState, ExportTone> = { queued: "info", completed: "success", failed: "destructive", expired: "muted" };

export const exportStateLabel: Record<ExportState, string> = { queued: "Exporting", completed: "Ready", failed: "Failed", expired: "Expired" };

const count = (n: number, one: string) => `${n.toLocaleString()} ${one}${n === 1 ? "" : "s"}`;

// "3 tickets, 1 comment, 0 docs, 2 files": what a zip holds, as both apps word it.
export const exportContents = ({ tickets, comments, docs, files }: ExportCounts): string =>
  `${count(tickets, "ticket")}, ${count(comments, "comment")}, ${count(docs, "doc")}, ${count(files, "file")}`;
