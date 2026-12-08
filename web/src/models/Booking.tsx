// A stretch of one weekday a booking page takes calls in: day 0 is Sunday, start and end are HH:MM in the page's timezone.
export interface BookingWindow {
  day: number;
  start: string;
  end: string;
}

export interface BookingPage {
  user_id: string;
  workspace_id: string;
  slug: string;
  enabled: boolean;
  timezone: string;
  hours: BookingWindow[];
  duration_minutes: number;
  buffer_minutes: number;
  notice_minutes: number;
  link: string;
  email: string;
  url: string;
  email_ready: boolean;
}

export type BookingPagePatch = Partial<Omit<BookingPage, "user_id" | "url" | "email_ready">>;

export interface BookingChallenge {
  token: string;
  bits: number;
}

export interface PublicBookingPage {
  slug: string;
  name: string;
  timezone: string;
  duration_minutes: number;
  slots: string[];
  challenge: BookingChallenge;
  email_invites: boolean;
  turnstile_site_key?: string;
}

export interface BookingRequest {
  starts_at: string;
  name: string;
  company: string;
  email: string;
  note: string;
  timezone: string;
  website: string;
  challenge: string;
  nonce: string;
  turnstile: string;
}

export interface BookingReceipt {
  id: string;
  token: string;
  starts_at: string;
  ends_at: string;
  link?: string;
}

export interface BookingView {
  id: string;
  slug: string;
  name: string;
  visitor_name: string;
  starts_at: string;
  ends_at: string;
  timezone: string;
  duration_minutes: number;
  link?: string;
  cancelled: boolean;
  slots: string[];
}

// Monday first, as the week reads in the hours editor; the value is the server's day number.
export const WEEKDAYS = [
  { day: 1, label: "Monday" },
  { day: 2, label: "Tuesday" },
  { day: 3, label: "Wednesday" },
  { day: 4, label: "Thursday" },
  { day: 5, label: "Friday" },
  { day: 6, label: "Saturday" },
  { day: 0, label: "Sunday" },
] as const;

export const DURATION_OPTIONS = [15, 20, 30, 45, 60, 90];
export const BUFFER_OPTIONS = [0, 5, 10, 15, 30, 60];
export const NOTICE_OPTIONS = [0, 60, 120, 240, 720, 1440, 2880];

export const minutesLabel = (minutes: number): string => {
  if (minutes === 0) return "None";
  if (minutes % 1440 === 0) return minutes === 1440 ? "1 day" : `${minutes / 1440} days`;
  if (minutes % 60 === 0) return minutes === 60 ? "1 hour" : `${minutes / 60} hours`;
  return `${minutes} min`;
};

export const visitorTimezone = (): string => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

const dayKey = (iso: string, timeZone: string) =>
  new Intl.DateTimeFormat("en-CA", { timeZone, year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date(iso));

export interface SlotDay {
  key: string;
  slots: string[];
}

// The slots grouped by the day they fall on in timeZone, in order.
export const slotDays = (slots: string[], timeZone: string): SlotDay[] => {
  const days: SlotDay[] = [];
  for (const slot of slots) {
    const key = dayKey(slot, timeZone);
    const last = days.at(-1);
    if (last?.key === key) {
      last.slots.push(slot);
      continue;
    }
    days.push({ key, slots: [slot] });
  }
  return days;
};

export const formatTime = (iso: string, timeZone: string) =>
  new Intl.DateTimeFormat(undefined, { timeZone, hour: "2-digit", minute: "2-digit" }).format(new Date(iso));

export const formatDay = (iso: string, timeZone: string, weekday: "short" | "long" = "long") =>
  new Intl.DateTimeFormat(undefined, { timeZone, weekday, day: "numeric", month: weekday === "long" ? "long" : "short" }).format(new Date(iso));

// A call's time in plain words, such as "Monday 2 November, 09:00 to 09:30".
export const formatCall = (startsAt: string, endsAt: string, timeZone: string) =>
  `${formatDay(startsAt, timeZone)}, ${formatTime(startsAt, timeZone)} to ${formatTime(endsAt, timeZone)}`;

// A booking's cancel and reschedule link carries its token after the #, so it never reaches a server log.
export const manageLink = (slug: string, id: string, token: string) => `/book/${slug}/manage/${id}#${token}`;

// A booking page that is off or gone, and a manage link with a wrong token, both answer 404.
export const isNotFound = (error: unknown): boolean => (error as { response?: { status?: number } } | null)?.response?.status === 404;

// One weekday in the hours editor: its first stretch is edited, any later ones made over MCP ride along unchanged.
export interface BookingDay {
  day: number;
  on: boolean;
  start: string;
  end: string;
  more: BookingWindow[];
}

export const hoursToDays = (hours: BookingWindow[]): BookingDay[] =>
  WEEKDAYS.map(({ day }) => {
    const [first, ...more] = hours.filter((w) => w.day === day);
    return { day, on: !!first, start: first?.start ?? "09:00", end: first?.end ?? "17:00", more };
  });

export const daysToHours = (days: BookingDay[]): BookingWindow[] =>
  days.filter((d) => d.on).flatMap((d) => [{ day: d.day, start: d.start, end: d.end }, ...d.more]);
