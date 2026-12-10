// A person's calendar feed; url comes only in the answer that made it, the one time it is shown.
export interface CalendarFeed {
  on: boolean;
  created_at?: string;
  url?: string;
}
