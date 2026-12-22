import { queryOptions, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { api, errorMessage } from "@/api/client";
import { patchAnythingElse, patchQuestion, type Clarification, type ClarificationAnswerInput, type ClarificationQuestion, type ClarificationRound } from "@nexul/client-core/clarification";
import type { Conversation } from "@nexul/client-core/chat";
import type { DocChangeRequests } from "@nexul/client-core/docChanges";
import { requires } from "@nexul/client-core/requires";
import type { Doc, DocListItem, DocWatchers, SaveDocFormData } from "@/models/Doc";
import { getChatConversationsKey } from "@/hooks/ChatHooks";
import { followEach, type LiveFollower } from "@/lib/live";

export const getDocsKey = "getDocs";
export const getDocKey = "getDoc";
export const getDocWatchersKey = "getDocWatchers";
export const getDocClarificationKey = "getDocClarification";
export const getDocChangeRequestsKey = "getDocChangeRequests";

export const useFetchDocs = () =>
  useQuery({
    queryKey: [getDocsKey],
    queryFn: async () => (await api.get<DocListItem[]>("/api/docs")).data,
  });

// Project-scoped list; the sidebar tree renders each doc directly under its project, no "Docs" row.
export const useFetchDocsByProject = (projectId: string) =>
  useQuery({
    queryKey: [getDocsKey, "byProject", projectId],
    queryFn: async () =>
      (await api.get<DocListItem[]>("/api/docs", { params: { project_id: projectId } })).data,
    enabled: !!projectId,
  });

// Shared by the doc page and the hover prefetch of whatever opens it.
export const docQuery = (id: string | undefined) =>
  queryOptions({
    queryKey: [getDocKey, id],
    queryFn: async () => (await api.get<Doc>(`/api/docs/${id}`)).data,
    enabled: !!id,
  });

export const useFetchDoc = (id: string | undefined) => useQuery(docQuery(id));

export const useFetchDocClarification = (id: string | undefined) =>
  useQuery({
    queryKey: [getDocClarificationKey, id],
    queryFn: async () => (await api.get<Clarification>(`/api/docs/${id}/clarification`)).data,
    enabled: !!id,
  });

export const useFetchDocChangeRequests = (id: string | undefined) =>
  useQuery({
    queryKey: [getDocChangeRequestsKey, id],
    queryFn: async () => (await api.get<DocChangeRequests>(`/api/docs/${id}/change-requests`)).data,
    enabled: !!id,
  });

// Accept answers with the saved doc; doc.updated and the change frame bring the rest.
export const useDecideDocChange = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async ({ id, accept }: { id: string; accept: boolean }) => {
      await api.post(`/api/docs/${docId}/change-requests/${id}/${accept ? "accept" : "decline"}`);
      return accept;
    }),
    onSuccess: async (accepted) => {
      toast.success(accepted ? "Change accepted" : "Change declined");
      await Promise.all([
        client.invalidateQueries({ queryKey: [getDocChangeRequestsKey, docId] }),
        accepted && client.invalidateQueries({ queryKey: [getDocKey, docId] }),
      ]);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Lists go stale rather than refetch: only their snippet, which the server derives from the body, can lag.
export const docChanged = (client: QueryClient, doc: Doc) => {
  client.setQueryData<Doc>([getDocKey, doc.id], (old) => old && doc);
  const { title, folder_id, version, archived, locked, updated_at } = doc;
  client.setQueriesData<DocListItem[]>({ queryKey: [getDocsKey] }, (list) =>
    list?.some((item) => item.id === doc.id)
      ? list.map((item) => (item.id === doc.id ? { ...item, title, folder_id, version, archived, locked, updated_at } : item))
      : list,
  );
  void client.invalidateQueries({ queryKey: [getDocsKey], refetchType: "none" });
  client.setQueriesData<Conversation[]>({ queryKey: [getChatConversationsKey] }, (list) =>
    list?.some((c) => c.doc_id === doc.id && c.doc_title !== title)
      ? list.map((c) => (c.doc_id === doc.id ? { ...c, doc_title: title } : c))
      : list,
  );
};

export const useCreateDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async (input: SaveDocFormData) => (await api.post<Doc>("/api/docs", input)).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getDocsKey] });
      toast.success("Doc created");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The doc page edits through its live session; this REST save is the follow-up of a doc created with pasted files.
export const useUpdateDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async ({ id, title, body }: { id: string; title: string; body: string }) =>
      (await api.put<Doc>(`/api/docs/${id}`, { title, body })).data),
    onSuccess: async (_, vars) => {
      await client.invalidateQueries({ queryKey: [getDocsKey] });
      await client.invalidateQueries({ queryKey: [getDocKey, vars.id] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useArchiveDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async (id: string) => (await api.post<Doc>(`/api/docs/${id}/archive`)).data),
    onSuccess: async (_, id) => {
      await client.invalidateQueries({ queryKey: [getDocsKey] });
      await client.invalidateQueries({ queryKey: [getDocKey, id] });
      toast.success("Doc archived");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useRestoreDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async (id: string) => (await api.post<Doc>(`/api/docs/${id}/restore`)).data),
    onSuccess: async (_, id) => {
      await client.invalidateQueries({ queryKey: [getDocsKey] });
      await client.invalidateQueries({ queryKey: [getDocKey, id] });
      toast.success("Doc restored");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSetDocLocked = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:lock", async ({ id, locked }: { id: string; locked: boolean }) =>
      (await api.post<Doc>(`/api/docs/${id}/${locked ? "lock" : "unlock"}`)).data),
    onSuccess: async (_, { id, locked }) => {
      await client.invalidateQueries({ queryKey: [getDocsKey] });
      await client.invalidateQueries({ queryKey: [getDocKey, id] });
      toast.success(locked ? "Doc locked" : "Doc unlocked");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// projectId "" duplicates the doc in its own project.
export const useCloneDoc = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:clone", async ({ id, projectId }: { id: string; projectId: string }) =>
      (await api.post<Doc>(`/api/docs/${id}/clone`, { project_id: projectId })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getDocsKey] });
      toast.success("Doc cloned");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useFetchDocWatchers = (docId: string) =>
  useQuery({
    queryKey: [getDocWatchersKey, docId],
    queryFn: async () => (await api.get<DocWatchers>(`/api/docs/${docId}/watchers`)).data,
    enabled: !!docId,
  });

// Watching is the viewer's own; the response is the doc's watchers as they now stand, so it replaces the cache.
export const useSetDocWatching = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:read", async (watching: boolean) => {
      const url = `/api/docs/${docId}/watchers/me`;
      return (watching ? await api.put<DocWatchers>(url) : await api.delete<DocWatchers>(url)).data;
    }),
    onSuccess: (watchers) => {
      client.setQueryData([getDocWatchersKey, docId], watchers);
      toast.success(watchers.watching ? "Watching this doc" : "Stopped watching this doc");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

const patchCachedQuestion = (client: QueryClient, saved: ClarificationQuestion) =>
  client.setQueryData<Clarification>([getDocClarificationKey, saved.doc_id], (c) => c && patchQuestion(c, saved));

// An answer or a skip; the saved question patches the cache so the next row opens at once.
export const useAnswerDocQuestion = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async ({ questionId, answer }: { questionId: string; answer: ClarificationAnswerInput }) =>
      (await api.put<ClarificationQuestion>(`/api/docs/${docId}/clarification/questions/${questionId}`, answer)).data),
    onSuccess: async (saved) => {
      patchCachedQuestion(client, saved);
      await client.invalidateQueries({ queryKey: [getDocClarificationKey, docId] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useClearDocAnswer = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async (questionId: string) =>
      (await api.delete<ClarificationQuestion>(`/api/docs/${docId}/clarification/questions/${questionId}`)).data),
    onSuccess: async (saved) => {
      patchCachedQuestion(client, saved);
      await client.invalidateQueries({ queryKey: [getDocClarificationKey, docId] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSaveAnythingElse = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async ({ round, text }: { round: number; text: string }) =>
      (await api.put<ClarificationRound>(`/api/docs/${docId}/clarification/rounds/${round}/anything-else`, { text })).data),
    onSuccess: async (saved) => {
      client.setQueryData<Clarification>([getDocClarificationKey, docId], (c) => c && patchAnythingElse(c, saved));
      await client.invalidateQueries({ queryKey: [getDocClarificationKey, docId] });
      toast.success("Saved");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useCloseClarification = (docId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("docs:write", async () => (await api.post<Clarification>(`/api/docs/${docId}/clarification/close`)).data),
    onSuccess: (closed) => {
      client.setQueryData([getDocClarificationKey, docId], closed);
      toast.success("Questions closed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface DocPayload {
  doc: Doc;
  actor_id?: string;
}

// Watcher and clarification frames name their doc by id (internal/docs/events.go WatchedDoc).
interface DocRefPayload {
  doc: { id: string };
}

const clarificationTopics = [
  "doc.clarification.round_posted",
  "doc.clarification.round_answered",
  "doc.clarification.answer_saved",
  "doc.clarification.answer_cleared",
  "doc.clarification.anything_else_saved",
];

const changeTopics = ["doc.change_proposed", "doc.change_accepted", "doc.change_declined"];

const refetch = (client: QueryClient, queryKey: unknown[]) => client.invalidateQueries({ queryKey, exact: true });

// A deleted folder's docs move to another one; the frame names it, so they move in place.
const followFolderDeleted = (client: QueryClient, from: string, to: string) => {
  const move = <T extends { folder_id: string }>(doc: T): T => (doc.folder_id === from ? { ...doc, folder_id: to } : doc);
  client.setQueriesData<DocListItem[]>({ queryKey: [getDocsKey] }, (list) => (list?.some((d) => d.folder_id === from) ? list.map(move) : list));
  client.setQueriesData<Doc>({ queryKey: [getDocKey] }, (doc) => doc && move(doc));
};

const setClarificationClosed = (client: QueryClient, docID: string, closed: boolean) =>
  client.setQueriesData<DocListItem[]>({ queryKey: [getDocsKey] }, (list) =>
    list?.some((d) => d.id === docID) ? list.map((d) => (d.id === docID ? { ...d, clarification_closed: closed } : d)) : list,
  );

// A removed round hands the doc back to the round before it, which the frame does not say is closed.
const refetchListsHolding = (client: QueryClient, docID: string) =>
  client.invalidateQueries({ queryKey: [getDocsKey], predicate: (q) => (q.state.data as DocListItem[] | undefined)?.some((d) => d.id === docID) === true });

const docGone = (client: QueryClient, id: string) => {
  client.setQueriesData<DocListItem[]>({ queryKey: [getDocsKey] }, (list) => (list?.some((d) => d.id === id) ? list.filter((d) => d.id !== id) : list));
  return refetch(client, [getDocKey, id]);
};

export const docFollower: LiveFollower = {
  "doc.created": ({ doc }: DocPayload, { client }) => Promise.all([refetch(client, [getDocsKey]), refetch(client, [getDocsKey, "byProject", doc.project_id])]),
  "doc.updated": ({ doc, actor_id: actorID }: DocPayload, { client }) => {
    docChanged(client, doc);
    // An edit makes its editor a watcher; one already watching changes nothing there.
    const watchers = client.getQueryData<DocWatchers>([getDocWatchersKey, doc.id]);
    if (!actorID || watchers?.watchers.some((w) => w.user_id === actorID)) return;
    return refetch(client, [getDocWatchersKey, doc.id]);
  },
  "doc.moved": ({ doc }: DocPayload, { client }) => docChanged(client, doc),
  // A deleted or trashed doc leaves every list, and an open page of it refetches into its not-found state.
  "doc.deleted": ({ id }: { id: string }, { client }) => docGone(client, id),
  "doc.trashed": ({ id }: { id: string }, { client }) => docGone(client, id),
  "doc.restored": ({ doc }: DocPayload, { client }) =>
    Promise.all([
      client.invalidateQueries({ queryKey: [getDocsKey] }),
      refetch(client, [getDocKey, doc.id]),
      // A run that ended while the doc was in the trash sent no frame.
      refetch(client, [getDocClarificationKey, doc.id]),
    ]),
  "doc.folder.deleted": ({ folder, moved_to_folder_id: to }: { folder: { id: string }; moved_to_folder_id: string }, { client }) =>
    followFolderDeleted(client, folder.id, to),
  "doc.watchers.changed": ({ doc }: DocRefPayload, { client }) => refetch(client, [getDocWatchersKey, doc.id]),
  ...followEach(changeTopics, ({ doc }: DocRefPayload, { client }) => refetch(client, [getDocChangeRequestsKey, doc.id])),
  ...followEach(clarificationTopics, ({ doc }: DocRefPayload, { client }) => refetch(client, [getDocClarificationKey, doc.id])),
  "doc.clarification.round_started": ({ doc }: DocRefPayload, { client }) => {
    setClarificationClosed(client, doc.id, false);
    return refetch(client, [getDocClarificationKey, doc.id]);
  },
  "doc.clarification.round_ended": ({ doc, removed }: DocRefPayload & { removed?: boolean }, { client }) =>
    Promise.all([refetch(client, [getDocClarificationKey, doc.id]), removed && refetchListsHolding(client, doc.id)]),
  "doc.clarification.closed": ({ doc }: DocRefPayload, { client }) => {
    setClarificationClosed(client, doc.id, true);
    return refetch(client, [getDocClarificationKey, doc.id]);
  },
};
