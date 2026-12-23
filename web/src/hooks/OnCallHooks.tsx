import { useQuery } from "@tanstack/react-query";

import { onCallWithinReach, weekPath, type OnCall, type OnCallShift, type OnCallWeek } from "@nexul/client-core/onCall";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { getEpisodeKey } from "@/hooks/EpisodeHooks";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";
import { countLabel } from "@/utils/CountUtility";

const getOnCallKey = "getOnCall";
const getOnCallShiftsKey = "getOnCallShifts";

export const useFetchOnCall = (projectId: string, enabled = true) =>
  useQuery({
    queryKey: [getOnCallKey, projectId],
    queryFn: async () => (await api.get<OnCall>(`/api/projects/${projectId}/on-call`)).data,
    enabled: enabled && !!projectId,
  });

// Every week between two instants on the rotations whose stacks the viewer reads; the server limits a range to 62 days.
export const useFetchOnCallShifts = (workspaceId: string, from: string, to: string) =>
  useQuery({
    queryKey: [getOnCallShiftsKey, workspaceId, from, to],
    queryFn: async () => (await api.get<{ shifts: OnCallShift[] }>(`/api/workspaces/${workspaceId}/on-call`, { params: { from, to } })).data.shifts,
    enabled: () => !!workspaceId && onCallWithinReach(new Date(from), Date.now()),
  });

// An empty role turns the rotation off.
export const useSetOnCall = (projectId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (roleId: string) => (await api.put<OnCall>(`/api/projects/${projectId}/on-call`, { role_id: roleId })).data),
    refresh: [[getOnCallKey, projectId], [getOnCallShiftsKey]],
    done: (onCall) => (onCall.role_id ? `${onCall.role} is on call` : "Nobody is on call"),
  });

const weekRefresh = (projectId: string) => [[getOnCallKey, projectId], [getOnCallShiftsKey]];

// Asks someone else on the rotation to take one of the viewer's weeks; it stays theirs until that person accepts.
export const useOfferWeek = (projectId: string) =>
  useChange({
    mutationFn: requires("stacks:read", async ({ week, to }: { week: OnCallWeek; to: string }) => (await api.post<OnCall>(weekPath(projectId, week), { to })).data),
    refresh: weekRefresh(projectId),
    done: (_, { to }) => `Asked ${to}`,
  });

export const useWithdrawWeek = (projectId: string) =>
  useChange({
    mutationFn: requires("stacks:read", async (week: OnCallWeek) => (await api.delete<OnCall>(weekPath(projectId, week))).data),
    refresh: weekRefresh(projectId),
    done: "Request withdrawn",
  });

export const useAnswerWeek = (projectId: string) =>
  useChange({
    mutationFn: requires("stacks:read", async ({ week, accept }: { week: OnCallWeek; accept: boolean }) => (await api.put<OnCall>(weekPath(projectId, week), { accept })).data),
    refresh: weekRefresh(projectId),
    done: (_, { week, accept }) => (accept ? "The week is yours" : `The week stays ${week.login}'s`),
  });

// Takes up everything on the stack that paged the viewer, needing no more than to have been paged for it.
export const useAcknowledgePage = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:read", async () => (await api.put<{ acknowledged: number }>(`/api/stacks/${stackId}/page-acknowledgement`)).data),
    refresh: [[getEpisodeKey, stackId]],
    done: ({ acknowledged }) => `Acknowledged ${countLabel(acknowledged, "outage", "outages")}, quiet for 30 minutes`,
  });

// Someone gaining or losing the role moves whose week it is. The turn itself passes on Monday with no frame.
export const onCallFollower: LiveFollower = {
  ...followEach(["stack.on_call_changed", "stack.on_call_handover"], ({ project_id }: { project_id: string }, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getOnCallKey, project_id] }), client.invalidateQueries({ queryKey: [getOnCallShiftsKey] })]),
  ),
  "stack.on_call_paged": ({ stack_id }: { stack_id: string }, { client }) => client.invalidateQueries({ queryKey: [getEpisodeKey, stack_id] }),
  ...followEach(["role.updated", "workspace.member.updated", "workspace.member.removed"], (_payload: unknown, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getOnCallKey] }), client.invalidateQueries({ queryKey: [getOnCallShiftsKey] })]),
  ),
};
