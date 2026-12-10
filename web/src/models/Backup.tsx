import { z } from "zod";

export const BackupMaxKeep = 365;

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
}

export interface BackupSettingsPatch {
  enabled?: boolean;
  endpoint?: string;
  region?: string;
  bucket?: string;
  prefix?: string;
  access_key_id?: string;
  secret_access_key?: string;
  keep?: number;
}

export const backupConfigured = (s: BackupSettings) => s.endpoint !== "" && s.bucket !== "" && s.access_key_id !== "" && s.secret_access_key_set;

// Keep stays text in the form, so an emptied field reads as wrong rather than as zero.
export const BackupScheduleFormSchema = z.object({
  keep: z
    .string()
    .trim()
    .regex(/^\d+$/, "Enter a whole number")
    .refine((v) => Number(v) >= 1 && Number(v) <= BackupMaxKeep, `From 1 to ${BackupMaxKeep}`),
  enabled: z.boolean(),
});

export type BackupScheduleFormData = z.infer<typeof BackupScheduleFormSchema>;

export const backupScheduleValues = (s: BackupSettings): BackupScheduleFormData => ({ keep: String(s.keep), enabled: s.enabled });

const isEndpoint = (raw: string) => {
  try {
    const u = new URL(raw);
    if (u.username !== "" || u.password !== "" || u.pathname.replace(/\/$/, "") !== "" || u.search !== "") return false;
    if (u.protocol === "https:") return true;
    return u.protocol === "http:" && ["localhost", "127.0.0.1", "[::1]"].includes(u.hostname);
  } catch {
    return false;
  }
};

// The bucket's form; a blank secret keeps the saved one, so it is required only for a first bucket.
export const backupBucketFormSchema = (secretSaved: boolean) =>
  z.object({
    endpoint: z.string().trim().refine(isEndpoint, "An https address with no path, such as https://s3.example.com"),
    region: z.string().trim(),
    bucket: z
      .string()
      .trim()
      .regex(/^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$/, "3 to 63 lowercase letters, digits, dots and hyphens"),
    prefix: z.string().trim(),
    access_key_id: z.string().trim().min(1, "Enter the access key ID"),
    secret_access_key: z
      .string()
      .trim()
      .refine((v) => secretSaved || v !== "", "Enter the secret access key"),
  });

export type BackupBucketFormData = z.infer<ReturnType<typeof backupBucketFormSchema>>;

export const backupBucketValues = (s: BackupSettings): BackupBucketFormData => ({
  endpoint: s.endpoint,
  region: s.region,
  bucket: s.bucket,
  prefix: s.prefix,
  access_key_id: s.access_key_id,
  secret_access_key: "",
});

// What a check or a save sends: every field as typed, the secret only when one was typed.
export const backupBucketPatch = (data: Record<string, string>): BackupSettingsPatch => {
  const { secret_access_key: secret = "", ...rest } = data;
  return { ...rest, ...(secret.trim() !== "" && { secret_access_key: secret.trim() }) };
};

// One row per thing a backup, a restore and retention need the key to be allowed to do.
export const backupChecks = [
  { key: "list", label: "List the folder", why: "The list of backups is read from the bucket." },
  { key: "write", label: "Upload a file", why: "Each night's copy is uploaded." },
  { key: "read", label: "Download it again", why: "A restore downloads the copy and checks it." },
  { key: "delete", label: "Delete it", why: "Backups past Keep are deleted, or the bucket only grows." },
];
