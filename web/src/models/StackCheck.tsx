import { z } from "zod";

export const CHECK_KINDS = ["http", "heartbeat"] as const;
export type CheckKind = (typeof CHECK_KINDS)[number];

export type CheckStatus = "pending" | "up" | "down" | "unreachable";

export const checkKindLabel: Record<CheckKind, string> = {
  http: "Uptime and certificate",
  heartbeat: "Heartbeat",
};

// One probe or ping; code is the answer's HTTP status, absent when none came.
export interface CheckResult {
  at: string;
  status: CheckStatus;
  code?: number;
}

// A check as the stack's checks read answers it, the newest 30 results last.
export interface StackCheck {
  id: string;
  stack_id: string;
  kind: CheckKind;
  name: string;
  hostname?: string;
  path?: string;
  interval_seconds: number;
  grace_seconds: number;
  enabled: boolean;
  status: CheckStatus;
  status_code?: number;
  checked_at?: string;
  failing_since?: string;
  cert_expires_at?: string;
  history: CheckResult[];
  // Set once, on the create or rotate that made a heartbeat's ping URL.
  ping_url?: string;
}

export interface StackChecks {
  checks: StackCheck[];
  // The stack's own hostnames, which are all an uptime check may probe.
  hostnames: string[];
  // Set while alerts of unreachable uptime checks are held back, on any stack: the server itself is the likely cause.
  paused_since?: string;
}

export interface CheckInput {
  kind?: CheckKind;
  name?: string;
  hostname?: string;
  path?: string;
  interval_seconds?: number;
  grace_seconds?: number;
  enabled?: boolean;
  rotate_token?: boolean;
}

// Minutes in the form, seconds on the wire; the server holds the same bounds. Two decimals still give each second back.
const inMinutes = (seconds: number) => Math.round((seconds / 60) * 100) / 100;
const wholeMinutes = (saved: number | undefined) =>
  z.coerce.number<number>().refine((n) => Number.isInteger(n) || (saved !== undefined && n === inMinutes(saved)), "Whole minutes");

// The server counts seconds, so a check an agent made may run every 90 of them: that stands until its minutes are changed.
export const checkFormSchema = (saved?: Pick<StackCheck, "interval_seconds" | "grace_seconds">) => z
  .object({
    kind: z.enum(CHECK_KINDS),
    name: z.string().trim().max(80, "80 characters at most"),
    hostname: z.string(),
    path: z.string().trim().regex(/^\/(?!\/)\S*$/, "A path starting with /, such as /health"),
    interval_minutes: wholeMinutes(saved?.interval_seconds).min(1, "Once a minute at most"),
    grace_minutes: wholeMinutes(saved?.grace_seconds).min(0).max(1440, "A day at most"),
  })
  .refine((d) => d.kind !== "http" || d.hostname !== "", { path: ["hostname"], message: "Pick one of the stack's hostnames" })
  .refine((d) => d.interval_minutes <= (d.kind === "http" ? 60 : 10080), { path: ["interval_minutes"], message: "An hour at most, a week for a heartbeat" });

export type CheckFormData = z.infer<ReturnType<typeof checkFormSchema>>;

export const checkFormValues = (hostnames: string[], check?: StackCheck): CheckFormData => ({
  kind: check?.kind ?? (hostnames.length > 0 ? "http" : "heartbeat"),
  name: check?.name ?? "",
  hostname: check?.hostname ?? hostnames[0] ?? "",
  path: check?.path || "/",
  interval_minutes: check ? inMinutes(check.interval_seconds) : 1,
  grace_minutes: check ? inMinutes(check.grace_seconds) : 5,
});

// A heartbeat takes no hostname or path, and an uptime check no grace.
export const checkInputOf = (d: CheckFormData, editing: boolean): CheckInput => {
  const http = d.kind === "http";
  return {
    ...(!editing && { kind: d.kind }),
    // On an edit an emptied name goes too, and the server gives the check its default one.
    ...((editing || d.name !== "") && { name: d.name }),
    ...(http && !editing && { hostname: d.hostname }),
    ...(http && { path: d.path }),
    interval_seconds: Math.round(d.interval_minutes * 60),
    ...(!http && { grace_seconds: Math.round(d.grace_minutes * 60) }),
  };
};

// What a person may read of a result: up or down with its code, or that no answer came. Never more.
export const checkOutcome = (kind: CheckKind, status: CheckStatus, code?: number): string => {
  if (status === "pending") return "Not run yet";
  if (kind === "heartbeat") return status === "up" ? "Pinged" : "No ping in time";
  if (status === "unreachable") return "Could not be reached";
  return `${status === "up" ? "Up" : "Down"} · ${code ?? ""}`;
};

export const checkTone = (c: Pick<StackCheck, "enabled" | "status" | "failing_since">): "success" | "warning" | "destructive" | "muted" => {
  if (!c.enabled || c.status === "pending") return "muted";
  if (c.failing_since) return "destructive";
  return c.status === "up" ? "success" : "warning";
};
