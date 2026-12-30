import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { DocFolder } from "@/models/DocFolder";

export const getDocFoldersKey = "getDocFolders";

// A publish or unpublish is a doc.folder.updated frame, so the Public mark follows it without a reload.
const ofProject = { key: (p: { folder: { project_id: string } }) => p.folder.project_id };

const docFoldersQuery = defineQuery({
  key: getDocFoldersKey,
  fetch: (projectId: string | undefined) => api.get<DocFolder[]>(`/api/docs/folders?project_id=${encodeURIComponent(projectId ?? "")}`),
  refreshes: { "doc.folder.created": ofProject, "doc.folder.updated": ofProject, "doc.folder.deleted": ofProject },
  // A published folder's address is a random one that opens it to whoever holds it; that it is published stays known.
  kept: (folders) => folders.map((folder) => ({ ...folder, ...(folder.public && { public: { ...folder.public, site: "", url: "" } }) })),
});

export const useFetchDocFolders = (projectId: string | undefined) => useQuery({ ...docFoldersQuery.options(projectId), enabled: !!projectId });
