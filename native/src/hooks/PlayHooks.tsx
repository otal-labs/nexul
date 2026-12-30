import { hashKey, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { DryRun } from "@nexul/client-core/dryRun";
import type { PlayStage } from "@nexul/client-core/plays";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { runStateChanged } from "@/hooks/TrailHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { useServerAnswered } from "@/lib/keptAnswers";
import { defineQuery, untilPushedOptions } from "@/lib/liveQuery";
import { autoPlayRequest, playRequest, type AutoPlay, type ListedPlay, type PlayType, type WorkspacePlay } from "@/models/Play";

export const getWorkspacePlaysKey = "getWorkspacePlays";
export const getApplicablePlaysKey = "getApplicablePlays";
export const getAutoPlaysKey = "getAutoPlays";

// Each row carries what its runs say and how many auto plays are on, so a run's state move and an auto play's change refetch its workspace's list.
const workspacePlaysQuery = defineQuery({
  key: getWorkspacePlaysKey,
  fetch: (workspaceId: string) => api.get<WorkspacePlay[]>(`/api/workspaces/${workspaceId}/plays`),
  refreshes: {
    "play.created": { key: (p) => p.play.workspace_id },
    "play.updated": { key: (p) => p.play.workspace_id },
    "play.deleted": { key: (p) => p.workspace_id },
    "auto_play.created": { key: (p) => p.auto_play.workspace_id },
    "auto_play.updated": { key: (p) => p.auto_play.workspace_id },
    "auto_play.deleted": { key: (p) => p.workspace_id },
    "play.run": {
      patch: (client, frame) => {
        if (runStateChanged(frame)) void client.invalidateQueries({ queryKey: [getWorkspacePlaysKey, frame.workspace_id], exact: true });
      },
    },
  },
  kept: false,
});

export const useFetchWorkspacePlays = () => {
  const workspaceId = useCurrentWorkspaceId() ?? "";
  return useQuery({ ...workspacePlaysQuery.options(workspaceId), enabled: workspaceId !== "" });
};

// The bar steps aside for every ticket and thread, and this list is 60 KB in a busy workspace, so showing it again reads it only if something came meanwhile.
export const useBarPlays = (shown: boolean) => {
  const workspaceId = useCurrentWorkspaceId() ?? "";
  return useQuery({ ...workspacePlaysQuery.options(workspaceId), ...untilPushedOptions, enabled: shown && workspaceId !== "" });
};

// The plays a ticket or doc offers: enabled plays of that type the viewer may run in the project, at the ticket's stage.
const applicablePlaysQuery = defineQuery({
  key: getApplicablePlaysKey,
  fetch: (workspaceId: string, projectId: string, type: PlayType, stage: PlayStage | "any" | "") =>
    api.get<ListedPlay[]>(`/api/workspaces/${workspaceId}/plays/applicable?project_id=${projectId}&type=${type}${stage ? `&stage=${stage}` : ""}`),
  refreshes: {
    "play.created": { key: (p) => p.play.workspace_id },
    "play.updated": { key: (p) => p.play.workspace_id },
    "play.deleted": { key: (p) => p.workspace_id },
  },
  // What an input starts from is a value somebody typed, as an automation's is; the run sheet waits for it.
  kept: (plays) => plays.map((play) => ({ ...play, ...(play.inputs && { inputs: play.inputs.map(({ default: _default, ...input }) => input) }) })),
});

export const useFetchApplicablePlays = (projectId: string, type: PlayType, stage: PlayStage | undefined) => {
  const workspaceId = useCurrentWorkspaceId() ?? "";
  return useQuery({
    ...applicablePlaysQuery.options(workspaceId, projectId, type, stage ?? ""),
    enabled: workspaceId !== "" && projectId !== "" && (type !== "ticket" || stage !== undefined),
  });
};

// Whether that list has its inputs' defaults, which a kept one lacks: a run sent without them would start on empty values.
export const useApplicablePlaysAnswered = (projectId: string, type: PlayType, stage: PlayStage | undefined): boolean =>
  useServerAnswered(applicablePlaysQuery.options(useCurrentWorkspaceId() ?? "", projectId, type, stage ?? "").queryKey);

// The workspace's Investigate a crash, when the viewer may run it on the project's stacks; read only when asked for.
export const useInvestigatePlay = (projectId: string, enabled: boolean) => {
  const workspaceId = useCurrentWorkspaceId() ?? "";
  const { data } = useQuery({ ...applicablePlaysQuery.options(workspaceId, projectId, "stack", ""), enabled: enabled && workspaceId !== "" && projectId !== "" });
  return data?.find((play) => play.builtin_key === "investigate-crash" && play.can_run);
};

// The ticket plays of every stage the viewer may run in the project: what "@Agent <play>" in a ticket's thread can start.
export const useFetchTicketThreadPlays = (projectId: string | undefined) => {
  const workspaceId = useCurrentWorkspaceId() ?? "";
  return useQuery({ ...applicablePlaysQuery.options(workspaceId, projectId ?? "", "ticket", "any"), enabled: workspaceId !== "" && !!projectId });
};

const refetchAutoPlays = (client: QueryClient, workspaceId: string, playId: string) =>
  void client.invalidateQueries({ queryKey: [getAutoPlaysKey, workspaceId, playId], exact: true });

// A play's auto plays, oldest first; a frame refetches its own play's list alone.
const autoPlaysQuery = defineQuery({
  key: getAutoPlaysKey,
  fetch: (workspaceId: string, playId: string) => api.get<AutoPlay[]>(`/api/workspaces/${workspaceId}/plays/${playId}/auto-plays`),
  refreshes: {
    "auto_play.created": { patch: (client, p) => refetchAutoPlays(client, p.auto_play.workspace_id, p.auto_play.play_id) },
    "auto_play.updated": { patch: (client, p) => refetchAutoPlays(client, p.auto_play.workspace_id, p.auto_play.play_id) },
    "auto_play.deleted": { patch: (client, p) => refetchAutoPlays(client, p.workspace_id, p.play_id) },
  },
  kept: false,
});

export const useFetchAutoPlays = (workspaceId: string, playId: string, enabled: boolean) =>
  useQuery({ ...autoPlaysQuery.options(workspaceId, playId), enabled: enabled && workspaceId !== "" && playId !== "" });

// Only the switched row changes, so a refusal leaves another row's switch alone.
const showEnabled = (client: QueryClient, queryKey: string[], id: string, enabled: boolean) =>
  client.setQueryData<{ id: string; enabled: boolean }[]>(queryKey, (rows) => rows?.map((row) => (row.id === id ? { ...row, enabled } : row)));

// The switch answers at once. A read already out would put the old value back, so it is dropped, and the list is read again after the save.
const switching = <T extends { id: string; enabled: boolean }>(client: QueryClient, mutationKey: string[], keyOf: (row: T) => string[]) => ({
  mutationKey,
  onMutate: async ({ row, enabled }: { row: T; enabled: boolean }) => {
    await client.cancelQueries({ queryKey: keyOf(row), exact: true });
    showEnabled(client, keyOf(row), row.id, enabled);
  },
  onError: (_error: Error, { row }: { row: T }) => showEnabled(client, keyOf(row), row.id, row.enabled),
  // Only the list's last save out reads it again: a read sent sooner would answer without the ones still on their way.
  onSettled: (_answer: unknown, _error: Error | null, { row }: { row: T }) => {
    const list = hashKey(keyOf(row));
    const saving = client.isMutating({ mutationKey, predicate: (m) => hashKey(keyOf((m.state.variables as { row: T }).row)) === list });
    if (saving === 1) void client.invalidateQueries({ queryKey: keyOf(row), exact: true });
  },
});

export const useSetPlayEnabled = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", ({ row: play, enabled }: { row: WorkspacePlay; enabled: boolean }) =>
      api.patch<unknown>(`/api/workspaces/${play.workspace_id}/plays/${play.id}`, playRequest(play, enabled)),
    ),
    ...switching<WorkspacePlay>(client, [getWorkspacePlaysKey], (play) => [getWorkspacePlaysKey, play.workspace_id]),
  });
};

export const useSetAutoPlayEnabled = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("autoplays:write", ({ row: autoPlay, enabled }: { row: AutoPlay; enabled: boolean }) =>
      api.patch<AutoPlay>(`/api/workspaces/${autoPlay.workspace_id}/plays/${autoPlay.play_id}/auto-plays/${autoPlay.id}`, autoPlayRequest(autoPlay, enabled)),
    ),
    ...switching<AutoPlay>(client, [getAutoPlaysKey], (autoPlay) => [getAutoPlaysKey, autoPlay.workspace_id, autoPlay.play_id]),
  });
};

// Tests a saved auto play as if it were on now, saving and starting nothing; the answer lives on the mutation.
export const useDryRunAutoPlay = () =>
  useMutation({
    mutationFn: requires("autoplays:write", async (autoPlay: AutoPlay) =>
      api.post<DryRun>("/api/plays/dry-run", { workspace_id: autoPlay.workspace_id, play_id: autoPlay.play_id, auto_play_id: autoPlay.id }),
    ),
  });
