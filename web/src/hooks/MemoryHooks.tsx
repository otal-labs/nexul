import { useMutation, useQueries, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";
import { isTrailActive } from "@nexul/client-core/trail";

import { api, errorMessage } from "@/api/client";
import { getHistoryKey } from "@/hooks/HistoryHooks";
import { useFetchWorkspaces } from "@/hooks/WorkspaceHooks";
import type { InterviewAnswer, SaveInterviewAnswerInput } from "@/models/InterviewAnswer";
import type { InterviewTemplate } from "@/models/InterviewTemplate";
import type { CreateMemoryFormData, Memory } from "@/models/Memory";
import type { Project } from "@/models/Project";
import { type RunFrame, type RunPlace } from "@/models/Trail";
import type { Workspace } from "@/models/Workspace";
import { followEach, type LiveFollower } from "@/lib/live";

export const getMemoriesKey = "getMemories";
export const getMemoryKey = "getMemory";
export const getInterviewTemplateKey = "getInterviewTemplate";
export const getInterviewAnswersKey = "getInterviewAnswers";
const getProjectsKeyForClone = "getProjectsForClone";

// Workspace-wide list for the Memories page; the page groups these by project client-side.
export const useFetchMemories = (workspaceId: string) =>
  useQuery({
    queryKey: [getMemoriesKey, "byWorkspace", workspaceId],
    queryFn: async () =>
      (await api.get<Memory[]>("/api/memories", { params: { workspace_id: workspaceId } })).data,
    enabled: workspaceId !== "",
  });

export const useFetchMemoriesByProject = (projectId: string) =>
  useQuery({
    queryKey: [getMemoriesKey, "byProject", projectId],
    queryFn: async () => (await api.get<Memory[]>("/api/memories", { params: { project_id: projectId } })).data,
    enabled: projectId !== "",
  });

export const useFetchMemory = (id: string | undefined) =>
  useQuery({
    queryKey: [getMemoryKey, id],
    queryFn: async () => (await api.get<Memory>(`/api/memories/${id}`)).data,
    enabled: !!id,
  });

export const useCreateMemory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:write", async (input: CreateMemoryFormData) => (await api.post<Memory>("/api/memories", input)).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getMemoriesKey] });
      toast.success("Memory created");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface UpdateMemoryInput {
  id: string;
  title: string;
  when_to_use: string;
  body: string;
  always_included: boolean;
  // The version the edit started from; the server refuses the save once the memory has moved past it.
  expected_version?: number;
}

export const useUpdateMemory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:write", async ({ id, ...input }: UpdateMemoryInput) =>
      (await api.put<Memory>(`/api/memories/${id}`, input)).data),
    onSuccess: async (saved) => {
      // Seeded first, so the page never shows the older text between the save and the refetch.
      client.setQueryData<Memory>([getMemoryKey, saved.id], saved);
      await client.invalidateQueries({ queryKey: [getMemoriesKey] });
      await client.invalidateQueries({ queryKey: [getMemoryKey, saved.id] });
      toast.success("Memory saved");
    },
    onError: async (error, { id }) => {
      toast.error(errorMessage(error));
      // A refused stale save fetches the newer version, which raises the page's notice.
      await client.invalidateQueries({ queryKey: [getMemoryKey, id] });
    },
  });
};

// Saves the memory as it stands with one flag flipped; the caches patch first and roll back on failure.
export const useSetMemoryFlag = (flag: "always_included" | "footer") => {
  const client = useQueryClient();
  const patchLists = (id: string, value: boolean) => {
    client.setQueriesData<Memory[]>({ queryKey: [getMemoriesKey] }, (list) =>
      list?.map((m) => (m.id === id ? { ...m, [flag]: value } : m)),
    );
    client.setQueryData<Memory>([getMemoryKey, id], (m) => m && { ...m, [flag]: value });
  };
  return useMutation({
    mutationFn: requires("memories:write", async ({ memory, value }: { memory: Memory; value: boolean }) =>
      (
        await api.put<Memory>(`/api/memories/${memory.id}`, {
          title: memory.title,
          when_to_use: memory.when_to_use,
          body: memory.body,
          always_included: memory.always_included,
          expected_version: memory.version,
          [flag]: value,
        })
      ).data),
    onMutate: async ({ memory, value }) => {
      await client.cancelQueries({ queryKey: [getMemoriesKey] });
      await client.cancelQueries({ queryKey: [getMemoryKey, memory.id] });
      patchLists(memory.id, value);
    },
    onError: (error, { memory }) => {
      patchLists(memory.id, memory[flag]);
      toast.error(errorMessage(error));
    },
    onSettled: async (_, __, { memory }) => {
      await client.invalidateQueries({ queryKey: [getMemoriesKey] });
      await client.invalidateQueries({ queryKey: [getMemoryKey, memory.id] });
    },
  });
};

export const useDeleteMemory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:delete", async (id: string) => {
      await api.delete(`/api/memories/${id}`);
    }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getMemoriesKey] });
      toast.success("Memory deleted");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const memoryHistoryUrl = (memoryId: string) => `/api/memories/${memoryId}/history`;
export const memoryVersionUrl = (memoryId: string, version: number) => `/api/memories/${memoryId}/versions/${version}`;

export const useCloneMemory = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:clone", async ({ id, projectId }: { id: string; projectId: string }) =>
      (await api.post<Memory>(`/api/memories/${id}/clone`, { project_id: projectId })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getMemoriesKey] });
      toast.success("Memory cloned");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useFetchInterviewTemplate = (workspaceId: string) =>
  useQuery({
    queryKey: [getInterviewTemplateKey, workspaceId],
    queryFn: async () =>
      (await api.get<InterviewTemplate>("/api/memories/interview-template", { params: { workspace_id: workspaceId } }))
        .data,
    enabled: workspaceId !== "",
  });

// The template a project's Interview page asks, readable by anyone holding memories:read in that project.
export const useFetchProjectInterviewTemplate = (projectId: string) =>
  useQuery({
    queryKey: [getInterviewTemplateKey, "project", projectId],
    queryFn: async () =>
      (await api.get<InterviewTemplate>("/api/memories/interview-template", { params: { project_id: projectId } })).data,
  });

export const useSaveInterviewTemplate = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:template", async ({ workspaceId, body }: { workspaceId: string; body: string }) =>
      (await api.put<InterviewTemplate>("/api/memories/interview-template", { workspace_id: workspaceId, body })).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getInterviewTemplateKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useFetchInterviewAnswers = (projectId: string) =>
  useQuery({
    queryKey: [getInterviewAnswersKey, projectId],
    queryFn: async () =>
      (await api.get<InterviewAnswer[]>("/api/memories/interview-answers", { params: { project_id: projectId } })).data,
    enabled: projectId !== "",
  });

// No success toast: every Next and Skip saves, and the row ticking over is the confirmation.
export const useSaveInterviewAnswer = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("memories:write", async ({ skip, ...input }: SaveInterviewAnswerInput) => {
      if (skip) return (await api.post<InterviewAnswer>("/api/memories/interview-answers/skip", input)).data;
      return (await api.put<InterviewAnswer>("/api/memories/interview-answers", input)).data;
    }),
    onSuccess: async (saved) => {
      client.setQueryData<InterviewAnswer[]>([getInterviewAnswersKey, saved.project_id], (list) => {
        if (!list) return list;
        const same = (a: InterviewAnswer) => a.round === saved.round && a.question === saved.question;
        if (list.some(same)) return list.map((a) => (same(a) ? saved : a));
        return [...list, saved];
      });
      await client.invalidateQueries({ queryKey: [getInterviewAnswersKey, saved.project_id] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export interface CloneDestination {
  workspace: Workspace;
  projects: Project[];
}

// Every workspace the user belongs to, each with its own projects, for the "Clone to…" picker — grouped
// client-side since /api/projects only ever answers for one workspace at a time.
export const useFetchCloneDestinations = () => {
  const workspaces = useFetchWorkspaces();
  const workspaceList = workspaces.data ?? [];
  const results = useQueries({
    queries: workspaceList.map((w) => ({
      queryKey: [getProjectsKeyForClone, w.id],
      queryFn: async () => (await api.get<Project[]>("/api/projects", { params: { workspace_id: w.id } })).data,
      enabled: !!workspaces.data,
    })),
  });

  const isPending = workspaces.isPending || results.some((r) => r.isPending);
  const error = workspaces.error ?? results.find((r) => r.error)?.error ?? null;
  const data: CloneDestination[] | undefined =
    workspaces.data && results.every((r) => r.data)
      ? workspaceList.map((workspace, i) => ({ workspace, projects: results[i]?.data ?? [] }))
      : undefined;

  return { data, isPending, error };
};

// Memory frames carry the memory's place (internal/memories/events.go MemoryRef); a delete sends the same fields flat.
interface MemoryPlace {
  id: string;
  workspace_id: string;
  project_id: string;
}

const refetch = (client: QueryClient, queryKey: unknown[]) => client.invalidateQueries({ queryKey, exact: true });

// The workspace's list and the project's list are the two that hold a memory.
const refetchLists = (client: QueryClient, m: MemoryPlace) =>
  Promise.all([refetch(client, [getMemoriesKey, "byWorkspace", m.workspace_id]), refetch(client, [getMemoriesKey, "byProject", m.project_id])]);

const refetchMemory = (client: QueryClient, m: MemoryPlace) =>
  Promise.all([refetchLists(client, m), refetch(client, [getMemoryKey, m.id]), refetch(client, [getHistoryKey, memoryHistoryUrl(m.id)])]);

// A project's memory review switch (memories:read), refetched when an Owner flips it.
export const getMemoryReviewKey = "getMemoryReview";

export const memoryFollower: LiveFollower = {
  "memory.created": ({ memory }: { memory: MemoryPlace }, { client }) => refetchLists(client, memory),
  "memory.updated": ({ memory }: { memory: MemoryPlace }, { client }) => refetchMemory(client, memory),
  "memory.published": ({ memory }: { memory: MemoryPlace }, { client }) => refetchMemory(client, memory),
  "memory.review_changed": ({ project_id }: { project_id: string }, { client }) => refetch(client, [getMemoryReviewKey, project_id]),
  "memory.deleted": (memory: MemoryPlace, { client }) => refetchMemory(client, memory),
  ...followEach(["interview_answer.saved", "interview_answer.cleared"], ({ project_id }: { project_id: string }, { client }) =>
    refetch(client, [getInterviewAnswersKey, project_id]),
  ),
  // A finished interview run has written its project's memory and recorded its rounds.
  "play.run": (run: RunFrame & RunPlace, { client }) =>
    run.target_type === "interview" &&
    !isTrailActive(run.state) &&
    Promise.all([
      refetch(client, [getMemoriesKey, "byWorkspace", run.workspace_id]),
      refetch(client, [getMemoriesKey, "byProject", run.target_id]),
      refetch(client, [getInterviewAnswersKey, run.target_id]),
    ]),
};
