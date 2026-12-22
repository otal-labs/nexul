import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { CaseRun, PlayCase, PlayCaseDetail, PlayCasePage, SaveCaseFormData } from "@/models/PlayCase";

export const getPlayCasesKey = "getPlayCases";
export const getPlayCaseKey = "getPlayCase";

// A play's saved cases, live or archived, newest first, each with its last results; the server answers the newest 50.
export const useFetchPlayCases = (playId: string, archived: boolean) =>
  useQuery({
    queryKey: [getPlayCasesKey, playId, archived],
    queryFn: async () => (await api.get<PlayCasePage>("/api/plays/cases", { params: { play_id: playId, archived } })).data,
  });

// Read as the dialog opens and not followed after: what moved under the reader would be run unread.
export const useFetchPlayCase = (caseId: string) =>
  useQuery({
    queryKey: [getPlayCaseKey, caseId],
    queryFn: async () => (await api.get<PlayCaseDetail>(`/api/plays/cases/${caseId}`)).data,
    refetchOnMount: "always",
    refetchOnWindowFocus: false,
    gcTime: 0,
  });

const useCaseMutation = <V, R>(request: (vars: V) => Promise<R>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: request,
    onSuccess: async () => client.invalidateQueries({ queryKey: [getPlayCasesKey] }),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSaveCase = (trailId: string) =>
  useCaseMutation(requires("plays:write", async (body: SaveCaseFormData) => (await api.post<PlayCase>(`/api/plays/runs/${trailId}/case`, body)).data));

export const useArchiveCase = () =>
  useCaseMutation(requires("plays:write", async ({ id, archived }: { id: string; archived: boolean }) => api.patch(`/api/plays/cases/${id}`, { archived })));

export const useDeleteCase = () => useCaseMutation(requires("plays:write", async (id: string) => api.delete(`/api/plays/cases/${id}`)));

// Starts one agent run per version named, on the caller's own computer, with what the dialog showed.
export const useRunCase = (caseId: string) =>
  useCaseMutation(requires("plays:run", async (body: { versions: number[]; shown: string }) => (await api.post<CaseRun[]>(`/api/plays/cases/${caseId}/runs`, body)).data));

export const useStopCaseRun = () => useCaseMutation(requires("none", async (runId: string) => api.post(`/api/plays/case-runs/${runId}/stop`)));

export const playCaseFollower: LiveFollower = followEach(["play.case_changed"], ({ play_id }: { play_id: string }, { client }) =>
  client.invalidateQueries({ queryKey: [getPlayCasesKey, play_id] }),
);
