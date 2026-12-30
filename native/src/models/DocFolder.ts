import type { DocPublication } from "@nexul/client-core/docSharing";

import type { DocListItem } from "@/models/Doc";

/** A project's group of docs. */
export interface DocFolder {
  id: string;
  project_id: string;
  name: string;
  /** The folder this one sits inside; empty or missing for a top-level one. */
  parent_id?: string;
  /** Set while the folder is published as a public site. */
  public?: DocPublication;
}

// A doc's page on its folder's site, as the web's Public mark links it.
export const publicDocPath = (p: DocPublication, docId: string) => `${p.url || `/pub/${p.site}/`}${docId}`;

export type DocListRow = { kind: "folder"; key: string; name: string; count: number } | { kind: "doc"; key: string; doc: DocListItem };

const pathOf = (folder: DocFolder, byId: Map<string, DocFolder>, below: string[] = []): string => {
  const parent = byId.get(folder.parent_id ?? "");
  // A folder already on the path would go round for ever.
  if (!parent || below.includes(parent.id)) return folder.name;
  return `${pathOf(parent, byId, [...below, folder.id])} / ${folder.name}`;
};

// The docs under their folders, in the folders' order; one folder alone needs no name, and docs of an unread one come first.
export const docListRows = (docs: DocListItem[], folders: DocFolder[] | undefined): DocListRow[] => {
  const byId = new Map(folders?.map((folder) => [folder.id, folder]));
  const inside = new Map<string, DocListItem[]>();
  for (const doc of docs) {
    const id = byId.has(doc.folder_id) ? doc.folder_id : "";
    inside.set(id, [...(inside.get(id) ?? []), doc]);
  }
  const rowsOf = (id: string) => (inside.get(id) ?? []).map((doc): DocListRow => ({ kind: "doc", key: doc.id, doc }));
  if (inside.size < 2) return docs.map((doc) => ({ kind: "doc", key: doc.id, doc }));
  return [
    ...rowsOf(""),
    ...(folders ?? [])
      .filter((folder) => inside.has(folder.id))
      .flatMap((folder): DocListRow[] => [{ kind: "folder", key: `folder-${folder.id}`, name: pathOf(folder, byId), count: inside.get(folder.id)?.length ?? 0 }, ...rowsOf(folder.id)]),
  ];
};
