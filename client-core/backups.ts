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

// A restore as the card follows it: preparing until the copy is checked, then applied after the restart, or failed.
export interface RestoreState {
  name: string;
  state: "preparing" | "applied" | "failed";
  error?: string;
  at: string;
  kept_as?: string;
}

// A change waiting for a person to approve it on the web; a field it leaves out stays as it is.
export interface BackupProposal {
  id: string;
  enabled?: boolean;
  endpoint?: string;
  region?: string;
  bucket?: string;
  prefix?: string;
  access_key_id?: string;
  // Where the secrets manager keeps the key, never the key.
  secret_reference?: string;
  keep?: number;
  proposed_by: string;
  token_name?: string;
  proposed_at: string;
  // Why it can no longer be approved, only dismissed.
  blocked?: string;
  // Names the settings it was read beside; an approval sends it back.
  settings_revision: string;
}

// What the Owner reads back; the secret key is never sent, only whether one is stored.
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
  proposal?: BackupProposal;
}

// A bucket is usable once the four things a backup needs are saved; the secret is never read back, only whether it is.
export const backupConfigured = (s: { endpoint: string; bucket: string; access_key_id: string; secret_access_key_set: boolean }): boolean =>
  s.endpoint !== "" && s.bucket !== "" && s.access_key_id !== "" && s.secret_access_key_set;

export type BackupHeadline = "failed" | "on" | "off";

// The newest backup failing outranks the schedule's on or off, so a broken bucket is never shown as fine.
export const backupHeadline = (enabled: boolean, newest: { status: string } | undefined): BackupHeadline => {
  if (newest?.status === "failed") return "failed";
  return enabled ? "on" : "off";
};
