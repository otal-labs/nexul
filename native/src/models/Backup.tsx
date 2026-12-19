export const BackupStatus = {
  Running: "running",
  Completed: "completed",
  Failed: "failed",
} as const;

export type BackupStatus = (typeof BackupStatus)[keyof typeof BackupStatus];

// One copy of the instance database; found is one the bucket held before this instance saw it.
export interface Backup {
  id: string;
  name: string;
  status: BackupStatus;
  origin: "schedule" | "manual" | "found";
  size_bytes: number;
  error?: string;
  started_at: string;
  finished_at?: string;
  verified_at?: string;
}

export interface BackupPage {
  items: Backup[];
  total: number;
  has_more: boolean;
}

// Preparing until the copy is checked, then applied after the restart, or failed.
export interface RestoreState {
  name: string;
  state: "preparing" | "applied" | "failed";
  error?: string;
  at: string;
  kept_as?: string;
}

// The secret key is never sent, only whether one is stored.
export interface BackupSettings {
  enabled: boolean;
  endpoint: string;
  region: string;
  bucket: string;
  prefix: string;
  access_key_id: string;
  secret_access_key_set: boolean;
  keep: number;
  next_run_at?: string;
  restore?: RestoreState;
}
