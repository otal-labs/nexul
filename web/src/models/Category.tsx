import { z } from "zod";

import { formatDateParts } from "@/utils/TimeUtility";

export interface Category {
  id: string;
  project_id: string;
  name: string;
  position: number;
  /** Owner-configured suggested-palette hue, "" when unset — same shape as TicketType.color. */
  color: string;
  /** A cycle's first and last YYYY-MM-DD days; "" on both for a plain category (ADR 0275). */
  starts_on: string;
  ends_on: string;
  created_at: string;
  updated_at: string;
}

export const SaveCategoryFormSchema = z.object({
  project_id: z.string().trim().min(1, "A project is required"),
  name: z.string().trim().min(1, "Category name is required"),
  color: z.string(),
});

export type SaveCategoryFormData = z.infer<typeof SaveCategoryFormSchema>;

const DAY_MS = 86_400_000;

// The UTC day, the one the server reads a cycle by, so the board and ticket_list agree on which cycle is current.
export const utcToday = (now = new Date()): string => now.toISOString().slice(0, 10);

export const isCurrentCycle = (category: Category, today = utcToday()): boolean =>
  !!category.starts_on && category.starts_on <= today && today <= category.ends_on;

const daysBetween = (from: string, to: string) => Math.round((Date.parse(to) - Date.parse(from)) / DAY_MS);

const plural = (n: number) => `${n} ${n === 1 ? "day" : "days"}`;

// Where a cycle stands today: "3 days left", "Ends today", "Starts in 2 days" or "Ended"; "" for a plain category.
export const cycleTiming = (category: Category, today = utcToday()): string => {
  if (!category.starts_on) return "";
  if (today < category.starts_on) return `Starts in ${plural(daysBetween(today, category.starts_on))}`;
  if (today > category.ends_on) return "Ended";
  const left = daysBetween(today, category.ends_on);
  return left === 0 ? "Ends today" : `${plural(left)} left`;
};

// Read in local time, where Date would take a bare day as UTC and show the evening before.
const shortDay = (day: string) => {
  const [year = 0, month = 1, date = 1] = day.split("-").map(Number);
  return formatDateParts(new Date(year, month - 1, date), { day: "numeric", month: "short" });
};

// A cycle's days as "1 Dec – 14 Dec"; "" for a plain category.
export const cycleRange = (category: Category): string =>
  !category.starts_on ? "" : `${shortDay(category.starts_on)} – ${shortDay(category.ends_on)}`;
