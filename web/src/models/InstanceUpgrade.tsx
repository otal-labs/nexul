import type { VersionLatest } from "@/models/Version";

export const UpgradeRecordStatus = {
  Pending: "pending",
  Started: "started",
  Completed: "completed",
  Failed: "failed",
} as const;

export type UpgradeRecordStatus = (typeof UpgradeRecordStatus)[keyof typeof UpgradeRecordStatus];

export interface InstanceUpgradeRecord {
  id: string;
  from_version: string;
  to_version: string;
  status: UpgradeRecordStatus;
  error: string;
  requested_by: string;
  created_at: string;
  updated_at: string;
}

// How far the one pass that hides secrets in runs saved before Nexul masked them has come.
export interface OldRunMasking {
  done: boolean;
  rows_checked: number;
  rows_changed: number;
  secrets_masked: number;
  /** Rows it could not write, left as they were. */
  rows_skipped: number;
  started_at: string;
  finished_at: string | null;
}

export interface InstanceUpgrade {
  version: string;
  channel: string;
  latest: VersionLatest | null;
  update_available: boolean;
  can_upgrade: boolean;
  reason: string;
  upgrade: InstanceUpgradeRecord | null;
  /** Absent on an instance with no such runs. */
  old_run_masking?: OldRunMasking | undefined;
}

// Both `pending` (record written) and `started` (helper running) mean the section polls and hides the button.
export const isUpgradeInProgress = (record: InstanceUpgradeRecord | null): boolean =>
  record?.status === UpgradeRecordStatus.Pending || record?.status === UpgradeRecordStatus.Started;
