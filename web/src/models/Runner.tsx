import { z } from "zod";

export const RequestKind = {
  Build: "build",
  Deploy: "deploy",
} as const;

export type RequestKind = (typeof RequestKind)[keyof typeof RequestKind];

export const RunningJobSchema = z.object({
  id: z.string(),
  kind: z.string(),
  service: z.string().optional(),
  triggered_by: z.string().optional(),
  started_at: z.string().optional(),
  // A deploy the viewer may not read, so its id is empty and nothing says whose it is.
  other_stack: z.boolean().optional(),
});

// One secrets manager as a runner last reported it; manager is the scheme of the references it resolves, such as op.
export const ManagerStateSchema = z.object({
  manager: z.string(),
  state: z.enum(["ready", "token rejected", "unreachable"]),
});

export type ManagerState = z.infer<typeof ManagerStateSchema>;

export const RunnerSchema = z.object({
  id: z.string().min(1),
  name: z.string(),
  connected: z.boolean(),
  last_seen: z.string(),
  running_job: RunningJobSchema.nullable(),
  version: z.string(),
  // The machine this runner belongs to (issue 05); empty until its first connect resolves one.
  machine: z.string().optional(),
  // The secrets managers it reported on its last connect; none when it holds no token.
  managers: z.array(ManagerStateSchema).optional(),
  // Its own commands switch as it reported on connect; absent while offline or from an older runner.
  shell: z.enum(["on", "off"]).optional(),
});

export type Runner =z.infer<typeof RunnerSchema>;

// A host runners connect from; runners reporting the same machine form a dispatch pool.
export const MachineSchema = z.object({
  id: z.string().min(1),
  name: z.string(),
  stack_root: z.string(),
  reported_hostname: z.string().optional(),
  first_seen: z.string(),
  last_seen: z.string(),
  // What the viewer holds on it: machines:see, machines:deploy, machines:write (Manage), machines:delete and
  // machines:shell (Run commands).
  actions: z.array(z.string()),
  // Whether Nexul may run commands on its runners; each runner also needs its own --allow-shell.
  shell_enabled: z.boolean().optional(),
  // The disk rule's switch, off until someone who manages the machine turns it on.
  disk_alert: z.boolean().optional(),
  // When its disk went over the rule; absent while it is under.
  disk_alert_since: z.string().optional(),
});

export type Machine = z.infer<typeof MachineSchema>;

export const QueuedJobSchema = z.object({
  id: z.string(),
  kind: z.string(),
  service: z.string().optional(),
  // A deploy the viewer may not read, so its id is empty and nothing says whose it is.
  other_stack: z.boolean().optional(),
  // The machine the job must run on; empty when any machine's runner may take it.
  target: z.string().optional(),
  triggered_by: z.string().optional(),
  requested_at: z.string().optional(),
});

export type QueuedJob = z.infer<typeof QueuedJobSchema>;

// Names become service names on the machine, so they share the installer's pattern.
export const RunnerEnrollmentFormSchema = z.object({
  name: z
    .string()
    .trim()
    .regex(/^[a-z0-9][a-z0-9-]{0,31}$/, "Use 1 to 32 lowercase letters, digits or dashes"),
});

export type RunnerEnrollmentFormData = z.infer<typeof RunnerEnrollmentFormSchema>;

// Set when the runner joins a known machine; otherwise the server names the machine after the computer's hostname.
export interface RunnerEnrollmentInput extends RunnerEnrollmentFormData {
  machine?: string | undefined;
}

export const RunnerEnrollmentSchema = z.object({
  code: z.string(),
  expires_at: z.string(),
  commands: z.object({ unix: z.string(), windows: z.string() }),
});

export type RunnerEnrollment = z.infer<typeof RunnerEnrollmentSchema>;

// An unused code its maker may still revoke; never the code itself. A computer's carries computer_id.
export interface OpenEnrollment {
  id: string;
  name: string;
  machine?: string;
  computer_id?: string;
  created_at: string;
  expires_at: string;
}
