import { z } from "zod";

/** A project's group of docs, at the top or inside another folder; the default one holds new docs and is never deleted or moved. */
export interface DocFolder {
  id: string;
  project_id: string;
  /** The folder it sits inside; empty at the top level. */
  parent_id: string;
  name: string;
  is_default: boolean;
  /** On, an agent's edit to one of the folder's own docs becomes a change request a person accepts. */
  review_required?: boolean;
  created_at: string;
  updated_at: string;
  /** What the viewer may do with it, its own rules included; only the list says. */
  actions?: string[];
  /** Set while the folder is published as a public site. */
  public?: DocPublication;
}

/** A folder's public site: its docs, readable by anyone at url, which a new publish replaces. */
export interface DocPublication {
  site: string;
  /** Empty while the instance has no address; the site is then at /pub/<site>/ on it. */
  url: string;
  indexable: boolean;
  published_by: string;
  published_at: string;
}

export const sitePath = (p: DocPublication) => p.url || `/pub/${p.site}/`;

export const DocFolderFormSchema = z.object({
  name: z.string().trim().min(1, "A name is required"),
});

export type DocFolderFormData = z.infer<typeof DocFolderFormSchema>;

export const PublishFolderFormSchema = z.object({
  public: z.boolean(),
  indexable: z.boolean(),
});

export type PublishFolderFormData = z.infer<typeof PublishFolderFormSchema>;
