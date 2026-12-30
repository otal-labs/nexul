import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";

import { AREA_PERMISSION, projectPermissions, type Area, type MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { grantsLess } from "@/lib/keptAnswers";
import { defineQuery } from "@/lib/liveQuery";
import { queryClient } from "@/lib/queryClient";
import type { Workspace } from "@/models/Workspace";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getWorkspacesKey = "getWorkspaces";

// Shared with push routing, which asks whether the viewer is still in a tapped notice's workspace outside any screen.
export const workspacesQuery = defineQuery({
  key: getWorkspacesKey,
  fetch: () => api.get<Workspace[]>("/api/workspaces"),
  refreshes: { "workspace.updated": "all", "workspace.archived": "all", "workspace.restored": "all" },
  untilPushed: true,
  narrows: (before, after) => grantsLess(before.map((w) => w.id), after.map((w) => w.id)),
});

export const useFetchWorkspaces = () => useQuery(workspacesQuery.options());

// The selected workspace is where every tab's data belongs, since the app only shows one workspace at a time.
export const useSelectedWorkspace = (): Workspace | undefined => {
  const selectedWorkspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data } = useFetchWorkspaces();
  return data?.find((workspace) => workspace.id === selectedWorkspaceId);
};

export const useCurrentWorkspaceId = (): string | undefined => useSelectedWorkspace()?.id;

export const getMyRoleKey = "getMyRole";

const roleNarrows = (before: MyWorkspaceInfo, after: MyWorkspaceInfo): boolean =>
  grantsLess(before.permissions, after.permissions) ||
  (before.projects ?? []).some((held) => grantsLess([held.project_id, ...held.actions], grantedIn(after, held.project_id)));

const grantedIn = ({ projects }: MyWorkspaceInfo, projectId: string): string[] => {
  const held = projects?.find((project) => project.project_id === projectId);
  return held ? [held.project_id, ...held.actions] : [];
};

// Shared with push routing, which checks a tapped ticket's workspace outside any screen. A role frame names no holder,
// so the viewer's own permissions in that workspace refetch and every gate follows them; a rule for a role names no
// workspace, so every workspace's refetch.
export const myRoleQuery = defineQuery({
  key: getMyRoleKey,
  fetch: (workspaceId: string | undefined) => api.get<MyWorkspaceInfo>(`/api/workspaces/${workspaceId}/me`),
  refreshes: { "role.updated": { key: (p) => p.workspace_id }, "access.grant.changed": "all" },
  untilPushed: true,
  narrows: roleNarrows,
});

// A screen opened from another workspace's notice names that workspace; everything else reads the selected one.
export const useFetchMyRole = (inWorkspace?: string) => {
  const selected = useCurrentWorkspaceId();
  const workspaceId = inWorkspace || selected;
  return useQuery({ ...myRoleQuery.options(workspaceId), enabled: !!workspaceId });
};

// Undefined until permissions first arrive; isFetched, since a failed read refetches as pending and must not blink.
// Answers for projectId from what the viewer holds in it (ADR 0148); with none, for any project they are in.
export const useAreaAccess = (projectId?: string): ((area: Area) => boolean) | undefined => {
  const { data, isFetched } = useFetchMyRole();
  if (!data && !isFetched) return undefined;
  const held = projectPermissions(data, projectId);
  return (area) => held.includes(AREA_PERMISSION[area]);
};

// The same answer read once, on a press: a list of a hundred links must not follow the viewer's role a hundred times.
export const areaAccessNow = (): ((area: Area) => boolean) | undefined => {
  const info = queryClient.getQueryData<MyWorkspaceInfo>(myRoleQuery.options(useWorkspaceStore.getState().selectedWorkspaceId ?? undefined).queryKey);
  if (!info) return undefined;
  const held = projectPermissions(info, undefined);
  return (area) => held.includes(AREA_PERMISSION[area]);
};

// F5 exception: repairs an empty or stale selection so the switcher and every workspace-scoped screen has one to read.
export const useEnsureWorkspaceSelected = () => {
  const { data } = useFetchWorkspaces();
  useEffect(() => {
    if (!data) return;
    const { selectedWorkspaceId, selectWorkspace } = useWorkspaceStore.getState();
    const stillMember = data.some((workspace) => workspace.id === selectedWorkspaceId);
    if (!stillMember) selectWorkspace(data[0]?.id ?? "");
  }, [data]);
};
