import { useCallback } from "react";
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { getDocKey, getDocsKey } from "@/hooks/DocHooks";
import type { Doc } from "@/models/Doc";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { sitePath, type DocFolder } from "@/models/DocFolder";
import { dropRow, type LiveFollower } from "@/lib/live";
import { folderPath } from "@/utils/DocFolderTreeUtility";

export const getDocFoldersKey = "getDocFolders";

// The default folder first, then creation order; a viewer without docs:write gets only folders holding a doc they can open.
export const docFoldersQuery = (projectId: string) =>
  queryOptions({
    queryKey: [getDocFoldersKey, projectId],
    queryFn: async () => (await api.get<DocFolder[]>("/api/docs/folders", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

export const useFetchDocFolders = (projectId: string) => useQuery(docFoldersQuery(projectId));

// Whether strangers reach this instance through a proxy whose forwarded addresses it doesn't trust, read when publishing.
export const useFetchPublishing = () =>
  useQuery({
    queryKey: ["getDocPublishing"],
    queryFn: async () => (await api.get<{ proxy_untrusted: boolean }>("/api/docs/publishing")).data,
  });

// A folder's path by id ("Clients / Acme"); a doc whose folder is not listed yet reads as the default folder's, as the list groups it.
export const useDocFolderNames = (projectId: string) => {
  const { data: folders } = useFetchDocFolders(projectId);
  const fallback = folders?.find((f) => f.is_default)?.name ?? "";
  return (folderId: string) => (folders && folderPath(folders, folderId)) || fallback;
};

export const useCreateDocFolder = () =>
  useChange({
    mutationFn: requires("docs:write", async (input: { projectId: string; parentId?: string | undefined; name: string }) =>
      (await api.post<DocFolder>("/api/docs/folders", { project_id: input.projectId, parent_id: input.parentId ?? "", name: input.name })).data),
    refresh: [[getDocFoldersKey]],
    done: "Folder created",
  });

export const useRenameDocFolder = () =>
  useChange({
    mutationFn: requires("docs:write", async (input: { id: string; name: string }) =>
      (await api.put<DocFolder>(`/api/docs/folders/${input.id}`, { name: input.name })).data),
    refresh: [[getDocFoldersKey]],
    done: "Folder renamed",
  });

// An empty parentId puts the folder at the top level; everything inside it moves with it.
export const useMoveDocFolder = () =>
  useChange({
    mutationFn: requires("docs:write", async (input: { id: string; parentId: string }) =>
      (await api.post<DocFolder>(`/api/docs/folders/${input.id}/move`, { parent_id: input.parentId })).data),
    refresh: [[getDocFoldersKey]],
    done: "Folder moved",
  });

// The folder goes with every folder inside it; their docs move to its parent, or the default folder; none is deleted.
export const useDeleteDocFolder = () =>
  useChange({
    mutationFn: requires("docs:write", async (id: string) => {
      await api.delete(`/api/docs/folders/${id}`);
    }),
    refresh: [[getDocFoldersKey], [getDocsKey]],
    done: "Folder deleted",
  });

// Publishing replaces the site's address only when it wasn't public; unpublishing answers 404 at once.
export const usePublishDocFolder = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:publish", async (input: { id: string; public: boolean; indexable: boolean }) =>
      input.public
        ? (await api.put<DocFolder>(`/api/docs/folders/${input.id}/publication`, { indexable: input.indexable })).data
        : (await api.delete<DocFolder>(`/api/docs/folders/${input.id}/publication`)).data),
    onSuccess: (folder) => {
      client.setQueryData<DocFolder[]>([getDocFoldersKey, folder.project_id], (list) => list?.map((f) => (f.id === folder.id ? { ...folder, ...(f.actions && { actions: f.actions }) } : f)));
      toast.success(folder.public ? "Folder published" : "Folder unpublished");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSetDocFolderReview = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async (input: { id: string; required: boolean }) =>
      (await api.put<DocFolder>(`/api/docs/folders/${input.id}/review`, { required: input.required })).data),
    onSuccess: (folder) => {
      client.setQueryData<DocFolder[]>([getDocFoldersKey, folder.project_id], (list) => list?.map((f) => (f.id === folder.id ? { ...f, review_required: !!folder.review_required } : f)));
      toast.success(folder.review_required ? "Agents' edits here now wait for review" : "Review turned off");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useMoveDoc = () =>
  useChange({
    mutationFn: requires("docs:write", async (input: { id: string; folderId: string }) =>
      (await api.post<Doc>(`/api/docs/${input.id}/move`, { folder_id: input.folderId })).data),
    refresh: (_, { id }) => [[getDocsKey], [getDocKey, id], [getDocFoldersKey]],
    done: "Doc moved",
  });

// Moving a doc into a published folder publishes it, so the move asks first and names the doc's public address.
export const useMoveDocAsking = () => {
  const client = useQueryClient();
  const { mutate: move } = useMoveDoc();
  const { open: confirm } = useConfirmationDialog();
  return useCallback(async (input: { id: string; folderId: string }) => {
    const target = client
      .getQueriesData<DocFolder[]>({ queryKey: [getDocFoldersKey] })
      .flatMap(([, list]) => list ?? [])
      .find((f) => f.id === input.folderId);
    const site = target?.public;
    if (site && !(await confirm({ title: "Make this doc public?", message: `${target.name} is published, so this makes the doc public at ${sitePath(site)}${input.id}.`, confirmLabel: "Move and publish" }))) return;
    move(input);
  }, [client, move, confirm]);
};

interface FolderPayload {
  folder: DocFolder;
}

interface FolderUpdatedPayload extends FolderPayload {
  previous_parent_id?: string;
}

interface GrantPayload {
  resource_type: string;
}

// Folders list in creation order, so a rename keeps its row's place.
export const docFolderFollower: LiveFollower = {
  // The frame names no project, so a folder's rule refetches every doc and folder list.
  "access.grant.changed": ({ resource_type }: GrantPayload, { client }) =>
    resource_type === "folder" &&
    Promise.all([client.invalidateQueries({ queryKey: [getDocsKey] }), client.invalidateQueries({ queryKey: [getDocFoldersKey] })]),
  "doc.folder.created": ({ folder }: FolderPayload, { client }) =>
    client.invalidateQueries({ queryKey: [getDocFoldersKey, folder.project_id], exact: true }),
  // A move changes which folders' rules reach the docs inside, so what each viewer may see is read again.
  "doc.folder.updated": ({ folder, previous_parent_id: from }: FolderUpdatedPayload, { client }) =>
    (from ?? folder.parent_id) === folder.parent_id
      ? client.setQueryData<DocFolder[]>([getDocFoldersKey, folder.project_id], (list) => list?.map((f) => (f.id === folder.id ? { ...folder, ...(f.actions && { actions: f.actions }) } : f)))
      : Promise.all([client.invalidateQueries({ queryKey: [getDocsKey] }), client.invalidateQueries({ queryKey: [getDocFoldersKey, folder.project_id], exact: true })]),
  "doc.folder.deleted": ({ folder }: FolderPayload, { client }) => dropRow(client, [getDocFoldersKey, folder.project_id], folder.id),
};
