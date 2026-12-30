const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;

// Compact buckets for dense phone rows: "now", "5m", "3h", "2d".
export const formatRelativeTime = (iso: string, now: number = Date.now()): string => {
  const diffMs = now - new Date(iso).getTime();
  if (diffMs < MINUTE_MS) return "now";
  if (diffMs < HOUR_MS) return `${Math.floor(diffMs / MINUTE_MS)}m`;
  if (diffMs < DAY_MS) return `${Math.floor(diffMs / HOUR_MS)}h`;
  return `${Math.floor(diffMs / DAY_MS)}d`;
};

// The same age in a sentence; now has no default, since one read in render would freeze.
export const formatAgo = (iso: string, now: number): string => {
  const since = formatRelativeTime(iso, now);
  return since === "now" ? "just now" : `${since} ago`;
};

const pad = (n: number): string => String(n).padStart(2, "0");

// 24-hour wall clock, the minute a bot embed's footer names.
const formatClockTime = (d: Date): string => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

// One formatter for a whole list, since each is made in Java, and in UTC so it holds when the phone changes zone.
const dayFormat = (options: Intl.DateTimeFormatOptions) => {
  let made: Intl.DateTimeFormat | undefined;
  return (year: number, month: number, day: number): string => {
    made ??= new Intl.DateTimeFormat(undefined, { ...options, timeZone: "UTC" });
    return made.format(Date.UTC(year, month, day));
  };
};
const wholeDay = dayFormat({});
const shortDay = dayFormat({ day: "numeric", month: "short" });

const calendarDay = (d: Date): number => new Date(d).setHours(0, 0, 0, 0);

// Discord's footer form: "Today at 21:11", "Yesterday at 21:11", else the date and the minute.
export const formatCalendarTime = (iso: string, now: number = Date.now()): string => {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const days = Math.round((calendarDay(new Date(now)) - calendarDay(date)) / DAY_MS);
  if (days === 0) return `Today at ${formatClockTime(date)}`;
  if (days === 1) return `Yesterday at ${formatClockTime(date)}`;
  return `${wholeDay(date.getFullYear(), date.getMonth(), date.getDate())} ${formatClockTime(date)}`;
};

// The clock time beside a chat author's name.
export const formatMessageTime = (iso: string): string => formatClockTime(new Date(iso));

const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// A chat day divider, as the web writes it: "Today", "Yesterday", "Mon 21 Sep", the year only when it is not this one;
// a day ahead, for a scheduled message, reads "Tomorrow".
export const formatDayLabel = (iso: string, now: number = Date.now()): string => {
  const date = new Date(iso);
  const days = Math.round((calendarDay(new Date(now)) - calendarDay(date)) / DAY_MS);
  if (days === 0) return "Today";
  if (days === 1) return "Yesterday";
  if (days === -1) return "Tomorrow";
  return formatDate(iso, now);
};

// The same inside a sentence: "today", "tomorrow", "on Mon 21 Sep".
export const formatOnDay = (iso: string, now: number): string => {
  const day = formatDayLabel(iso, now);
  return day === "Today" || day === "Tomorrow" ? day.toLowerCase() : `on ${day}`;
};

// A day without the relative words, "Mon 21 Sep", for a range whose ends must read alike.
export const formatDate = (iso: string, now: number = Date.now()): string => {
  const date = new Date(iso);
  const label = `${WEEKDAYS[date.getDay()]} ${date.getDate()} ${MONTHS[date.getMonth()]}`;
  return date.getFullYear() === new Date(now).getFullYear() ? label : `${label} ${date.getFullYear()}`;
};

// When a scheduled message posts: "Tomorrow at 09:00", "Fri 21 Nov at 09:00".
export const formatSendTime = (iso: string, now: number = Date.now()): string => `${formatDayLabel(iso, now)} at ${formatMessageTime(iso)}`;

// A bare YYYY-MM-DD day as "1 Dec", read as that calendar day rather than UTC midnight, which shows the evening before.
export const formatShortDay = (day: string): string => {
  const [year = 0, month = 1, date = 1] = day.split("-").map(Number);
  return shortDay(year, month - 1, date);
};
