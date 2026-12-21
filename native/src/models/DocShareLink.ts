/** A doc's read-only link for anyone who holds it; only the answer that creates it carries url. */
export interface DocShareLink {
  id: string;
  doc_id: string;
  created_by: string;
  created_at: string;
  expires_at: string;
  /** The last day (UTC, YYYY-MM-DD) someone opened it; empty until someone does. */
  last_used_on: string;
  url?: string;
}

/** How long a new link lives, in days, as the web offers; the server takes 1 to 365. */
export const SHARE_LINK_DAYS = [1, 7, 30, 90, 365] as const;
