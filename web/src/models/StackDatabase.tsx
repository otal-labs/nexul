import { z } from "zod";

export type DumpStatus = "running" | "succeeded" | "failed";

// Mirrors internal/deploy/databases_model.go's Dump: one backup of a stack's database.
export interface DatabaseDump {
  id: string;
  machine: string;
  file: string;
  in_bucket: boolean;
  bucket_error?: string;
  origin: "schedule" | "manual" | "restore";
  status: DumpStatus;
  error?: string;
  // What the database itself said, only for a viewer who may read the stack's logs.
  says?: string[];
  size_bytes: number;
  started_at: string;
  ended_at?: string;
}

export interface DatabaseRestore {
  id: string;
  dump_id: string;
  dump_at: string;
  before_dump_id?: string;
  step: "fetching" | "loading" | "saving" | "swapping";
  status: DumpStatus;
  error?: string;
  says?: string[];
  started_at: string;
  ended_at?: string;
}

export interface StackDatabase {
  engine: "postgres" | "mariadb";
  title: string;
  // Empty when a secrets manager holds it.
  name: string;
  machine: string;
  folder: string;
  enabled: boolean;
  keep: number;
  next_run_at?: string;
  failing: boolean;
  bucket: boolean;
  busy?: "backup" | "restore" | "clean-up";
  // Databases a restore that broke off set aside; they hold the data from before it.
  leftovers?: { name: string; bytes: number }[];
  dumps: DatabaseDump[];
  last_restore?: DatabaseRestore;
}

export interface DatabaseConnection {
  inside: string;
  network: string;
  outside?: string;
  machine: string;
  from_manager?: string[];
}

export interface DatabaseUsers {
  stacks: { id: string; name: string }[];
  // Others that use it which the viewer may not see.
  more: number;
}

export interface Connected {
  stack_id: string;
  variable: string;
  network: string;
  database_deploy?: { id: string };
}

export const KEEP_CHOICES = [1, 3, 7, 14, 30];

export const restoreSteps: Record<DatabaseRestore["step"], string> = {
  fetching: "Bringing the backup to the machine",
  loading: "Loading the backup beside the live data",
  saving: "Backing up what is there now",
  swapping: "Swapping the two",
};

const madeBy: Record<DatabaseDump["origin"], string> = { schedule: "nightly", manual: "by hand", restore: "made before a restore" };

export interface DumpState {
  tone: "warning" | "destructive" | "success";
  label: string;
  detail: string;
}

export const dumpState = (dump: DatabaseDump, bucket: boolean): DumpState => {
  if (dump.status === "running") return { tone: "warning", label: "Running", detail: madeBy[dump.origin] };
  if (dump.status === "failed") return { tone: "destructive", label: "Failed", detail: dump.error ?? "" };
  if (dump.bucket_error) return { tone: "warning", label: "Only on its machine", detail: dump.bucket_error };
  const where = dump.in_bucket ? `on ${dump.machine} and in the bucket` : `${bucket ? "only " : ""}on ${dump.machine}`;
  return { tone: bucket && !dump.in_bucket ? "warning" : "success", label: "Good", detail: `${madeBy[dump.origin]}, ${where}` };
};

export const goodDumps = (database: StackDatabase) => database.dumps.filter((d) => d.status === "succeeded");

// What a deleted stack leaves of its backups; the server keeps them 30 days (DumpsOutliveStack).
export const leftBehind = (database: StackDatabase): string => {
  const kept = goodDumps(database);
  if (kept.length === 0) return " Its database has no backup.";
  const bucket = kept.some((d) => d.in_bucket) ? ", and in the instance's backup bucket" : "";
  const count = kept.length === 1 ? "1 backup of its database stays" : `${kept.length} backups of its database stay`;
  return ` ${count} for 30 days in ${database.folder} under ${database.machine}'s stack root${bucket}, and then go.`;
};

export const connectSchema = z.object({
  stack_id: z.string().min(1, "Pick the app's stack"),
  variable: z.string().trim().regex(/^[A-Za-z_][A-Za-z0-9_]{0,99}$/, "Letters, digits and _"),
  replace: z.boolean(),
});

export type ConnectForm = z.infer<typeof connectSchema>;
