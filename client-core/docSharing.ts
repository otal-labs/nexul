/** A folder's public site: its docs, readable by anyone at url, which a new publish replaces. */
export interface DocPublication {
  site: string;
  /** Empty while the instance has no address; the site is then at /pub/<site>/ on it. */
  url: string;
  indexable: boolean;
  published_by: string;
  published_at: string;
}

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

/** How long a new link lives, in days; the server takes 1 to 365 and defaults to 30. */
export const SHARE_LINK_DAYS = [1, 7, 30, 90, 365] as const;
