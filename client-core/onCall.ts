// A project's on-call rotation (internal/deploy/oncall.go): role_id is empty while it has none, role once the role was
// deleted, and on_now while nobody who holds it can open the project's stacks.
export interface OnCall {
  role_id: string;
  role: string;
  on_now: string;
  until?: string;
  // Who has each week from this one on, and the logins a week can be handed to.
  weeks?: OnCallWeek[];
  people?: string[];
}

// One week of a rotation (ADR 0579): for is who handed it to login, asked is who login asked to take it and who has yet to answer.
export interface OnCallWeek {
  starts_at: string;
  ends_at: string;
  login: string;
  for?: string;
  asked?: string;
  asked_until?: string;
}

// The weeks worth a row: the next few, and later ones that are the viewer's, handed over, or being asked about.
export const shownWeeks = (weeks: OnCallWeek[], me: string): OnCallWeek[] =>
  weeks.filter((w, i) => i < 4 || w.login === me || !!w.for || !!w.asked);

// Why a week is someone's and what is being asked about it, "" for a usual turn nobody asks about.
export const weekNote = (week: OnCallWeek, me: string): string => {
  const why = week.for ? `Taken over from ${week.for === me ? "you" : week.for}` : "";
  if (!week.asked) return why;
  const asked = week.asked === me ? `${week.login} asks you to take it` : `${week.asked} is asked to take it`;
  return [why, asked].filter(Boolean).join(". ");
};

// A week is named in paths by the Monday it starts on, in UTC as its turns are.
export const weekPath = (projectId: string, week: OnCallWeek): string => `/api/projects/${projectId}/on-call/weeks/${week.starts_at.slice(0, 10)}/offer`;

// One person's week, worked out from who holds the role now; only this week and later ones are ever sent.
export interface OnCallShift {
  project_id: string;
  login: string;
  // Who handed them the week.
  for?: string;
  starts_at: string;
  ends_at: string;
}

const YEAR = 365 * 24 * 60 * 60 * 1000;

// The server works weeks out from this one on and refuses a range starting further off, so a calendar stepped there doesn't ask.
export const onCallWithinReach = (from: Date, now: number): boolean => Math.abs(from.getTime() - now) < YEAR;

// Who a crash pages now, in words for the rotation's settings.
export const onCallText = (onCall: OnCall | undefined, until: (iso: string) => string): string => {
  if (!onCall?.role_id) return "Off. Nobody is paged.";
  if (!onCall.role) return "This role no longer exists, so nobody is paged. Pick another.";
  if (!onCall.on_now) return `Nobody with the role ${onCall.role} can open this project's stacks, so nobody is paged.`;
  const giver = onCall.weeks?.[0]?.for;
  return `${onCall.on_now} is on call${giver ? ` for ${giver}` : ""}${onCall.until ? ` until ${until(onCall.until)}` : ""}.`;
};
