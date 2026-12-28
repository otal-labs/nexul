import { z } from "zod";

export interface RunningJob {
  id: string;
  kind: string;
  service?: string | undefined;
  triggered_by?: string | undefined;
  started_at?: string | undefined;
  // A deploy the viewer may not read, so its id is empty and nothing says whose it is.
  other_stack?: boolean | undefined;
}

// One secrets manager as a runner last reported it; manager is the scheme of the references it resolves, such as op.
export interface ManagerState {
  manager: string;
  state: "ready" | "token rejected" | "unreachable";
}

export interface Runner {
  id: string;
  name: string;
  connected: boolean;
  last_seen: string;
  running_job: RunningJob | null;
  version: string;
  // The machine this runner belongs to (issue 05); empty until its first connect resolves one.
  machine?: string | undefined;
  // The secrets managers it reported on its last connect; none when it holds no token.
  managers?: ManagerState[] | undefined;
  // Its own commands switch as it reported on connect; absent while offline or from an older runner.
  shell?: "on" | "off" | undefined;
}

// A host runners connect from; runners reporting the same machine form a dispatch pool.
export interface Machine {
  id: string;
  name: string;
  stack_root: string;
  reported_hostname?: string | undefined;
  first_seen: string;
  last_seen: string;
  // What the viewer holds on it: machines:see, machines:deploy, machines:write (Manage), machines:delete and
  // machines:shell (Run commands).
  actions: string[];
  // Whether Nexul may run commands on its runners; each runner also needs its own --allow-shell.
  shell_enabled?: boolean | undefined;
  // The disk rule's switch, off until someone who manages the machine turns it on.
  disk_alert?: boolean | undefined;
  // When its disk went over the rule; absent while it is under.
  disk_alert_since?: string | undefined;
}

export interface QueuedJob {
  id: string;
  kind: string;
  service?: string | undefined;
  // A deploy the viewer may not read, so its id is empty and nothing says whose it is.
  other_stack?: boolean | undefined;
  // The machine the job must run on; empty when any machine's runner may take it.
  target?: string | undefined;
  triggered_by?: string | undefined;
  requested_at?: string | undefined;
}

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

export interface RunnerEnrollment {
  code: string;
  expires_at: string;
  commands: { unix: string; windows: string };
}

// An unused code its maker may still revoke; never the code itself. A computer's carries computer_id.
export interface OpenEnrollment {
  id: string;
  name: string;
  machine?: string;
  computer_id?: string;
  created_at: string;
  expires_at: string;
}
