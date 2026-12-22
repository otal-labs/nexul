// A project's on-call rotation (internal/deploy/oncall.go): role_id is empty while it has none, role once the role was
// deleted, and on_now while nobody who holds it can open the project's stacks.
export interface OnCall {
  role_id: string;
  role: string;
  on_now: string;
  until?: string;
}

// One person's week, worked out from who holds the role now; only this week and later ones are ever sent.
export interface OnCallShift {
  project_id: string;
  login: string;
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
  return `${onCall.on_now} is on call${onCall.until ? ` until ${until(onCall.until)}` : ""}.`;
};
