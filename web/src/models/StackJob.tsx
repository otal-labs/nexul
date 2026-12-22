import { z } from "zod";

import { looksLikeCron, validZone } from "@/models/Schedule";

export type JobRunStatus = "running" | "succeeded" | "failed";

export const jobRunLabel: Record<JobRunStatus, string> = { running: "Running", succeeded: "Succeeded", failed: "Failed" };

// Mirrors internal/deploy/jobs.go's JobRun: one run of a job.
export interface JobRun {
  id: string;
  job_id: string;
  job_name: string;
  service: string;
  status: JobRunStatus;
  // Absent while it runs and when the command never ended by itself; error then says why.
  exit_code?: number;
  error?: string;
  duration_ms: number;
  started_at: string;
  ended_at?: string;
  // Only the read of one run carries it, and only for a viewer who may read the stack's logs.
  output?: string;
  output_withheld?: boolean;
}

export interface StackJob {
  id: string;
  stack_id: string;
  name: string;
  cron: string;
  timezone: string;
  service: string;
  // Empty for a viewer who may not change it, since it may hold a password.
  command: string;
  enabled: boolean;
  // Why it does not run though it is on: the stack has not deployed on its new machine yet.
  blocked?: string;
  next_run_at?: string;
  last_run?: JobRun;
}

export interface JobInput {
  name?: string;
  cron?: string;
  timezone?: string;
  service?: string;
  command?: string;
  enabled?: boolean;
}

export const jobFormSchema = z.object({
  name: z.string().trim().max(80, "80 characters at most"),
  cron: z.string().refine(looksLikeCron, "Five fields: minute, hour, day, month, weekday. Such as 0 2 * * *"),
  timezone: z.string().trim().refine((zone) => zone !== "" && validZone(zone), "Not a timezone. Such as Europe/London"),
  service: z.string().min(1, "Pick one of the stack's services"),
  command: z.string().refine((c) => c.trim() !== "", "What should it run?").max(4000, "4000 characters at most"),
});

export type JobFormData = z.infer<typeof jobFormSchema>;

export const jobFormValues = (services: string[], job?: StackJob): JobFormData => ({
  name: job?.name ?? "",
  cron: job?.cron ?? "0 2 * * *",
  timezone: job?.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
  service: job?.service ?? services[0] ?? "",
  command: job?.command ?? "",
});

// "Exit 1", or why there is no exit code; a success needs no second word.
export const jobRunDetail = (run: JobRun): string => {
  if (run.status !== "failed") return "";
  return run.error || `Exit ${run.exit_code ?? ""}`;
};
