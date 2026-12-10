import { z } from "zod";

export const MAX_MONTHLY_RUNS = 100000;
export const MIN_BREAKER_RUNS = 2;
export const MAX_BREAKER_RUNS = 50;

// Mirrors internal/plays.RunCaps: a workspace's caps on automatic runs, counted in runs started; 0 is off.
export interface RunCaps {
  workspace_id: string;
  monthly_runs: number;
  breaker_runs: number;
  used_this_month: number;
  month_start: string;
  updated_by: string;
}

// An empty field is no cap; typed digits stay text until the form sends them.
const capField = (min: number, max: number) =>
  z
    .string()
    .trim()
    .refine((v) => v === "" || (/^\d+$/.test(v) && Number(v) >= min && Number(v) <= max), `${min} to ${max.toLocaleString("en")}, or empty for none`);

export const RunCapsFormSchema = z.object({
  monthly_runs: capField(1, MAX_MONTHLY_RUNS),
  breaker_runs: capField(MIN_BREAKER_RUNS, MAX_BREAKER_RUNS),
});

export type RunCapsFormData = z.infer<typeof RunCapsFormSchema>;

export const capValue = (v: string) => (v.trim() === "" ? 0 : Number(v));

export const capText = (n: number) => (n > 0 ? String(n) : "");

// "12 of 200 this month", or "No limits" while neither cap is set.
export const capsSummary = (caps: RunCaps) => {
  if (caps.monthly_runs > 0) return `${caps.used_this_month} of ${caps.monthly_runs} this month`;
  if (caps.breaker_runs > 0) return "Loop breaker on";
  return "No limits";
};
