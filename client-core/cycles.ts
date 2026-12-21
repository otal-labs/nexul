import { isCurrentCycle, utcToday } from "@nexul/client-core/ticketViews";

// A category with both dates set is a cycle (ADR 0275); plain categories carry "" on both.
interface Dated {
  starts_on: string;
  ends_on: string;
}

const DAY_MS = 86_400_000;

const daysBetween = (from: string, to: string) => Math.round((Date.parse(to) - Date.parse(from)) / DAY_MS);

const plural = (n: number) => `${n} ${n === 1 ? "day" : "days"}`;

// Where a cycle stands today: "3 days left", "Ends today", "Starts in 2 days" or "Ended"; "" for a plain category.
export const cycleTiming = (category: Dated, today = utcToday()): string => {
  if (!category.starts_on) return "";
  if (today < category.starts_on) return `Starts in ${plural(daysBetween(today, category.starts_on))}`;
  if (today > category.ends_on) return "Ended";
  const left = daysBetween(today, category.ends_on);
  return left === 0 ? "Ends today" : `${plural(left)} left`;
};

// The ids of the cycles running today, which a "current" category filter keeps.
export const currentCycleIds = (categories: readonly (Dated & { id: string })[], today = utcToday()): Set<string> =>
  new Set(categories.filter((c) => isCurrentCycle(c, today)).map((c) => c.id));

// The one cycle a board without lanes names: the running one, else the next to start, else the last to end.
export const boardCycle = <C extends Dated>(categories: readonly C[], today = utcToday()): C | undefined => {
  const cycles = categories.filter((c) => !!c.starts_on);
  const byStart = [...cycles].sort((a, b) => a.starts_on.localeCompare(b.starts_on));
  return (
    cycles.find((c) => isCurrentCycle(c, today)) ??
    byStart.find((c) => c.starts_on > today) ??
    byStart.filter((c) => c.ends_on < today).at(-1)
  );
};
