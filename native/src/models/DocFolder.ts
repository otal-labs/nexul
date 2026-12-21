/** A project's group of docs; the phone reads only whether it is published. */
export interface DocFolder {
  id: string;
  project_id: string;
  name: string;
  /** Set while the folder is published as a public site. */
  public?: DocPublication;
}

/** A folder's public site: its docs, readable by anyone at url. */
export interface DocPublication {
  site: string;
  /** Empty while the instance has no address; the site is then at /pub/<site>/ on it. */
  url: string;
  indexable: boolean;
  published_by: string;
  published_at: string;
}

// A doc's page on its folder's site, as the web's Public mark links it.
export const publicDocPath = (p: DocPublication, docId: string) => `${p.url || `/pub/${p.site}/`}${docId}`;
