import { queryOptions, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { AxiosError } from "axios";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";
import type { DryRun } from "@nexul/client-core/dryRun";
import type { PlayStage } from "@nexul/client-core/plays";

import { api, errorMessage, type ApiErrorBody } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import type { AutoPlay, SaveAutoPlayRequest } from "@/models/AutoPlay";
import type { ListedPlay, Play, PlayRenameImpact, PlayType, SavePlayFormData, WorkspacePlay } from "@/models/Play";
import { RELEASE_NOTES_KEY, RETROSPECTIVE_KEY, SUMMARISE_CALL_KEY, toSavePlayRequest } from "@/models/Play";
import type { Ticket } from "@/models/Ticket";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { followEach, type LiveFollower } from "@/lib/live";

export const getWorkspacePlaysKey = "getWorkspacePlays";
export const getApplicablePlaysKey = "getApplicablePlays";
export const getAutoPlaysKey = "getAutoPlays";
export const getPlayRenameImpactKey = "getPlayRenameImpact";

export const useFetchWorkspacePlays = (workspaceId: string) =>
  useQuery({
    queryKey: [getWorkspacePlaysKey, workspaceId],
    queryFn: async () => (await api.get<WorkspacePlay[]>(`/api/workspaces/${workspaceId}/plays`)).data,
    enabled: workspaceId !== "",
  });

// A play's auto plays, oldest first, for its page.
export const useFetchAutoPlays = (workspaceId: string, playId: string) =>
  useQuery({
    queryKey: [getAutoPlaysKey, workspaceId, playId],
    queryFn: async () => (await api.get<AutoPlay[]>(`/api/workspaces/${workspaceId}/plays/${playId}/auto-plays`)).data,
    enabled: workspaceId !== "" && playId !== "",
  });

const autoPlaysPath = (workspaceId: string, playId: string) => `/api/workspaces/${workspaceId}/plays/${playId}/auto-plays`;

export const useCreateAutoPlay = (workspaceId: string, playId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("autoplays:write", async (input: SaveAutoPlayRequest) => (await api.post<AutoPlay>(autoPlaysPath(workspaceId, playId), input)).data),
    onSuccess: async () => {
      await Promise.all([refetchAutoPlays(client, workspaceId, playId), refetchPlaysList(client, workspaceId)]);
      toast.success("Auto play added, switched off until you turn it on");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useUpdateAutoPlay = (workspaceId: string, playId: string) => {
  const client = useQueryClient();
  const key = [getAutoPlaysKey, workspaceId, playId];
  const plays = [getWorkspacePlaysKey, workspaceId];
  return useMutation({
    mutationFn: requires("autoplays:write", async ({ id, input }: { id: string; input: SaveAutoPlayRequest }) =>
      (await api.patch<AutoPlay>(`${autoPlaysPath(workspaceId, playId)}/${id}`, input)).data),
    // The switch answers at once, in the play's own list and in the plays list the Agent page reads; a refused save
    // puts both back as they were.
    onMutate: async ({ id, input }) => {
      await Promise.all([client.cancelQueries({ queryKey: key, exact: true }), client.cancelQueries({ queryKey: plays, exact: true })]);
      const previous = client.getQueryData<AutoPlay[]>(key);
      const previousPlays = client.getQueryData<WorkspacePlay[]>(plays);
      const edit = (list: AutoPlay[]) => list.map((a) => (a.id === id ? { ...a, ...input } : a));
      client.setQueryData<AutoPlay[]>(key, (list) => list && edit(list));
      client.setQueryData<WorkspacePlay[]>(plays, (list) => list?.map((p) => (p.id === playId && p.auto_plays ? { ...p, auto_plays: edit(p.auto_plays) } : p)));
      return { previous, previousPlays };
    },
    onSuccess: (saved, _, context) => {
      const was = context.previous ?? context.previousPlays?.find((p) => p.id === playId)?.auto_plays;
      const before = was?.find((a) => a.id === saved.id);
      if (before && before.enabled !== saved.enabled) {
        toast.success(saved.enabled ? "Auto play switched on" : "Auto play switched off");
        return;
      }
      toast.success("Auto play saved");
    },
    onError: (error, _, context) => {
      client.setQueryData(key, context?.previous);
      client.setQueryData(plays, context?.previousPlays);
      toast.error(errorMessage(error));
    },
    onSettled: () => Promise.all([client.invalidateQueries({ queryKey: key, exact: true }), refetchPlaysList(client, workspaceId)]),
  });
};

// Tests an auto play, saved or as edited, without saving or starting anything; the answer lives on the mutation.
export const useDryRunAutoPlay = (workspaceId: string, playId: string) =>
  useChange({
    mutationFn: requires("autoplays:write", async ({ id, input }: { id: string | null; input: SaveAutoPlayRequest }) =>
      (await api.post<DryRun>("/api/plays/dry-run", { workspace_id: workspaceId, play_id: playId, auto_play_id: id ?? "", auto_play: input })).data),
  });

export const useDeleteAutoPlay = (workspaceId: string, playId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("autoplays:delete", async (id: string) => api.delete(`${autoPlaysPath(workspaceId, playId)}/${id}`)),
    onSuccess: async () => {
      await Promise.all([refetchAutoPlays(client, workspaceId, playId), refetchPlaysList(client, workspaceId)]);
      toast.success("Auto play deleted");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The run buttons a ticket or doc shows: enabled plays of that type the caller may fire on this project, at this stage.
export const useFetchApplicablePlays = (workspaceId: string, projectId: string, type: PlayType, stage: PlayStage | undefined) =>
  useQuery({
    queryKey: [getApplicablePlaysKey, workspaceId, projectId, type, stage ?? null],
    queryFn: async () =>
      (
        await api.get<ListedPlay[]>(`/api/workspaces/${workspaceId}/plays/applicable`, {
          params: { project_id: projectId, type, ...(stage ? { stage } : {}) },
        })
      ).data,
    enabled: workspaceId !== "" && projectId !== "" && (type !== "ticket" || stage !== undefined),
  });

// The ticket plays of every stage the caller may run on the project: what a ticket can be assigned to.
export const useFetchAssignablePlays = (workspaceId: string, projectId: string) =>
  useQuery({
    queryKey: [getApplicablePlaysKey, workspaceId, projectId, "ticket", "any"],
    queryFn: async () =>
      (await api.get<ListedPlay[]>(`/api/workspaces/${workspaceId}/plays/applicable`, { params: { project_id: projectId, type: "ticket", stage: "any" } })).data,
    enabled: workspaceId !== "" && projectId !== "",
  });

// The doc's seeded Clarify via AI, Update doc via AI and To tickets via AI plays, when the caller may run them on this project.
export const useDocBuiltinPlays = (projectId: string) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchApplicablePlays(workspaceId, projectId, "doc", undefined);
  return {
    clarify: plays?.find((p) => p.builtin_key === "clarify"),
    updateDoc: plays?.find((p) => p.builtin_key === "update-doc"),
    toTickets: plays?.find((p) => p.builtin_key === "to-tickets-via-ai"),
  };
};

// The seeded Draft release notes play: runnable when the caller may run it on this project, off when it is switched off and
// they may see that.
export const useReleaseNotesPlay = (projectId: string) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: applicable } = useFetchApplicablePlays(workspaceId, projectId, "doc", undefined);
  const { data: plays } = useFetchWorkspacePlays(workspaceId);
  return {
    runnable: applicable?.find((p) => p.builtin_key === RELEASE_NOTES_KEY),
    off: plays?.find((p) => p.builtin_key === RELEASE_NOTES_KEY && !p.enabled && p.can_write),
  };
};

// The seeded Summarise a call play while it is switched off, for someone who may switch it on.
export const useSummaryPlayOff = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchWorkspacePlays(workspaceId);
  return plays?.find((p) => p.builtin_key === SUMMARISE_CALL_KEY && !p.enabled && p.can_write);
};

// The seeded Draft retrospective play, when it is on and the caller may run it on this project.
export const useRetrospectivePlay = (projectId: string) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchApplicablePlays(workspaceId, projectId, "doc", undefined);
  return plays?.find((p) => p.builtin_key === RETROSPECTIVE_KEY);
};

const useSeededStackPlay = (projectId: string, key: string) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchApplicablePlays(workspaceId, projectId, "stack", undefined);
  return plays?.find((p) => p.builtin_key === key);
};

// The stack's seeded Investigate a crash play, when the caller may run it on this project.
export const useInvestigatePlay = (projectId: string) => useSeededStackPlay(projectId, "investigate-crash");

// The stack's seeded Fix vulnerabilities play, when the caller may run it on this project.
export const useFixVulnerabilitiesPlay = (projectId: string) => useSeededStackPlay(projectId, "fix-vulnerabilities");

// A ticket's stage is its current column's kind; the rail, the bottom bar and the decisions check notice read this one query.
export const useApplicableTicketPlays = (ticket: Ticket | undefined) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: statuses } = useFetchProjectStatuses(ticket?.project_id);
  const stage = statuses?.find((s) => s.id === ticket?.status)?.kind;
  return useFetchApplicablePlays(workspaceId, ticket?.project_id ?? "", "ticket", stage);
};

// A taken label comes back keyed under the label field; the play dialog shows it there rather than in a toast.
export const playLabelError = (error: unknown): string | undefined => {
  return (error as AxiosError<ApiErrorBody> | null)?.response?.data?.errors?.label?.[0];
};

const toastUnlessLabelError = (error: unknown) => {
  if (!playLabelError(error)) toast.error(errorMessage(error));
};

export const useCreatePlay = (workspaceId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", async (input: SavePlayFormData) =>
      (await api.post<Play>(`/api/workspaces/${workspaceId}/plays`, toSavePlayRequest(input))).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getWorkspacePlaysKey, workspaceId] });
      toast.success("Play created");
    },
    onError: toastUnlessLabelError,
  });
};

export const useUpdatePlay = (workspaceId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", async ({ playId, input }: { playId: string; input: SavePlayFormData }) =>
      (await api.patch<Play>(`/api/workspaces/${workspaceId}/plays/${playId}`, toSavePlayRequest(input))).data),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getWorkspacePlaysKey, workspaceId] });
      toast.success("Play updated");
    },
    onError: toastUnlessLabelError,
  });
};

// Asked fresh before the play dialog saves a new label, so it reflects the automations' latest pushed code.
export const playRenameImpactQuery = (workspaceId: string, playId: string, label: string) =>
  queryOptions({
    queryKey: [getPlayRenameImpactKey, workspaceId, playId, label],
    queryFn: async () =>
      (await api.get<PlayRenameImpact>(`/api/workspaces/${workspaceId}/plays/${playId}/rename-impact`, { params: { label } })).data,
    staleTime: 0,
  });

export const useDeletePlay = (workspaceId: string) =>
  useChange({
    mutationFn: requires("plays:delete", async (playId: string) => api.delete(`/api/workspaces/${workspaceId}/plays/${playId}`)),
    refresh: [[getWorkspacePlaysKey, workspaceId]],
    done: "Play deleted",
  });

// The plays page's list carries each play's auto plays and the count switched on, so an auto play's change refreshes it too.
const refetchPlaysList = (client: QueryClient, workspaceId: string) =>
  client.invalidateQueries({ queryKey: [getWorkspacePlaysKey, workspaceId], exact: true });

// A play's lists are its workspace's: the plays page and the run menus.
const refetchWorkspacePlays = (client: QueryClient, workspaceId: string) =>
  Promise.all([refetchPlaysList(client, workspaceId), client.invalidateQueries({ queryKey: [getApplicablePlaysKey, workspaceId] })]);

const refetchAutoPlays = (client: QueryClient, workspaceId: string, playId: string) =>
  client.invalidateQueries({ queryKey: [getAutoPlaysKey, workspaceId, playId], exact: true });

export const playFollower: LiveFollower = {
  ...followEach(["play.created", "play.updated"], ({ play }: { play: Play }, { client }) => refetchWorkspacePlays(client, play.workspace_id)),
  "play.deleted": ({ id, workspace_id }: { id: string; workspace_id: string }, { client }) =>
    Promise.all([refetchWorkspacePlays(client, workspace_id), refetchAutoPlays(client, workspace_id, id)]),
  ...followEach(["auto_play.created", "auto_play.updated"], ({ auto_play }: { auto_play: AutoPlay }, { client }) =>
    Promise.all([refetchAutoPlays(client, auto_play.workspace_id, auto_play.play_id), refetchPlaysList(client, auto_play.workspace_id)]),
  ),
  "auto_play.deleted": ({ play_id, workspace_id }: { play_id: string; workspace_id: string }, { client }) =>
    Promise.all([refetchAutoPlays(client, workspace_id, play_id), refetchPlaysList(client, workspace_id)]),
  "memory.deleted": ({ workspace_id }: { workspace_id: string }, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getAutoPlaysKey, workspace_id] }), refetchPlaysList(client, workspace_id)]),
  // A play's rule decides who sees it; its frame names no workspace, so every workspace's play lists refetch.
  "access.grant.changed": ({ resource_type }: { resource_type: string }, { client }) =>
    resource_type === "play" &&
    Promise.all([getWorkspacePlaysKey, getApplicablePlaysKey, getAutoPlaysKey].map((key) => client.invalidateQueries({ queryKey: [key] }))),
};
