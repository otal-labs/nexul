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
