import { z } from "zod";

import { describeSchedule } from "@nexul/client-core/autoPlayText";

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

// What the server calls a job nobody named (internal/deploy/jobs.go, defaultJobName): never its command, since a name goes
// into events and a command may hold a password.
const defaultName = (service: string, cron: string): string => {
  const letters = [...`${service}, ${cron}`];
  return letters.length > 80 ? `${letters.slice(0, 79).join("")}…` : letters.join("");
};

// A stored name as a person reads it: "worker, */15 * * * *" is "worker, every 15 minutes"; a name someone gave is as it is.
export const storedJobName = (name: string, service: string): string => {
  const cron = name.startsWith(`${service}, `) ? name.slice(service.length + 2) : "";
  if (!looksLikeCron(cron)) return name;
  const words = describeSchedule(cron, "UTC").replace(/, UTC$/, "");
  return words === "" || words.startsWith("A custom schedule") ? name : `${service}, ${words.charAt(0).toLowerCase()}${words.slice(1)}`;
};

// Without a name a job's command is what tells it apart, for a viewer who may read it: its first line, comments aside.
export const jobCommandTitle = (job: StackJob): string => {
  if (job.name !== defaultName(job.service, job.cron)) return "";
  const lines = job.command.split("\n").map((line) => line.trim()).filter((line) => line && !line.startsWith("#"));
  return lines.length > 1 ? `${lines[0]} …` : (lines[0] ?? "");
};

export const jobTitle = (job: StackJob): string => jobCommandTitle(job) || storedJobName(job.name, job.service);

// "Exit 1", or why there is no exit code; a success needs no second word.
export const jobRunDetail = (run: JobRun): string => {
  if (run.status !== "failed") return "";
  return run.error || `Exit ${run.exit_code ?? ""}`;
};
