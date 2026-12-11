import { useMemo } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useParams } from "react-router";
import { toast } from "sonner";
import type { WelcomeStep } from "@nexul/client-core/welcome";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getAccessGridKey } from "@/hooks/AccessGridHooks";
import { useFetchPermissionCatalog } from "@/hooks/PermissionHooks";
import { useFetchMyRole } from "@/hooks/WorkspaceHooks";
import { domainsOf } from "@/models/PermissionLevel";
import type { Role } from "@/models/Role";
import { roleChoices, type RoleChoice } from "@/models/RoleChoice";
import { getTeamKey } from "@/models/Team";
import type { Workspace } from "@/models/Workspace";
import type { LiveFollower } from "@/lib/live";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getWorkspaceRolesKey = "getWorkspaceRoles";

// The invite dropdown's source, so invites assign from the workspace's own catalog, never a hardcoded pair.
export const useFetchWorkspaceRoles = (workspaceId: string) =>
  useQuery({
    queryKey: [getWorkspaceRolesKey, workspaceId],
    queryFn: async () => (await api.get<Role[]>(`/api/workspaces/${workspaceId}/roles`)).data,
    enabled: workspaceId !== "",
  });

// The workspace's roles as a checklist reads them: which the viewer may give, judged against every role they hold.
export const useRoleChoices = (workspaceId: string): { choices: RoleChoice[] | undefined; error: Error | null } => {
  const roles = useFetchWorkspaceRoles(workspaceId);
  const me = useFetchMyRole(workspaceId);
  const catalog = useFetchPermissionCatalog();
  const choices = useMemo(
    () => roles.data && me.data && catalog.data && roleChoices(roles.data, me.data.roles ?? [], domainsOf(catalog.data)),
    [roles.data, me.data, catalog.data],
  );
  return { choices, error: roles.error ?? me.error ?? catalog.error };
};

interface RoleInput {
  name: string;
  description: string;
  actions: string[];
  welcome_steps: WelcomeStep[];
  show_locked_actions: boolean;
}

// `actions` must match the /api/permissions/catalog vocabulary exactly — unknowns drop silently server-side.
export const useCreateWorkspaceRole = (workspaceId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("roles:write", async (input: RoleInput) => (await api.post<Role>(`/api/workspaces/${workspaceId}/roles`, input)).data),
    onSuccess: async (role) => {
      // A new role sends no frame, so the access grid's role columns refetch here.
      await Promise.all([
        client.invalidateQueries({ queryKey: [getWorkspaceRolesKey, workspaceId] }),
        client.invalidateQueries({ queryKey: [getAccessGridKey, workspaceId], exact: true }),
      ]);
      toast.success(`${role.name} created`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useUpdateWorkspaceRole = (workspaceId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("roles:write", async ({ roleId, ...input }: RoleInput & { roleId: string }) =>
      (await api.patch<Role>(`/api/workspaces/${workspaceId}/roles/${roleId}`, input)).data),
    onSuccess: async (role) => {
      await client.invalidateQueries({ queryKey: [getWorkspaceRolesKey, workspaceId] });
      toast.success(`${role.name} saved`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteWorkspaceRole = (workspaceId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("roles:delete", async (roleId: string) =>
      api.delete(`/api/workspaces/${workspaceId}/roles/${roleId}`)),
    onSuccess: async () => {
      // Its holders lose it, and the delete's frame is role.updated, which the Team doesn't follow.
      await Promise.all([
        client.invalidateQueries({ queryKey: [getWorkspaceRolesKey, workspaceId] }),
        client.invalidateQueries({ queryKey: [getTeamKey], exact: true }),
      ]);
      toast.success("Role deleted");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface CloneWorkspaceRoleInput {
  role: Role;
  target: Workspace;
}

// The toast names the copy's new name only when the target already had a role by that name.
export const useCloneWorkspaceRole = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("roles:clone", async ({ role, target }: CloneWorkspaceRoleInput) =>
      (await api.post<Role>(`/api/workspaces/${role.workspace_id}/roles/${role.id}/clone`, { workspace_id: target.id }))
        .data),
    onSuccess: async (clone, { role, target }) => {
      await Promise.all([
        client.invalidateQueries({ queryKey: [getWorkspaceRolesKey, target.id] }),
        client.invalidateQueries({ queryKey: [getAccessGridKey, target.id], exact: true }),
      ]);
      const renamed = clone.name !== role.name ? ` as ${clone.name}` : "";
      toast.success(`Cloned ${role.name} to ${target.name}${renamed}`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const roleFollower: LiveFollower = {
  "role.updated": ({ workspace_id }: { workspace_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getWorkspaceRolesKey, workspace_id], exact: true }),
};

// The role the Access page's Roles and people tab has open, from its path, with whether the viewer may give and take it.
export const useOpenRole = () => {
  const { roleId } = useParams();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: roles } = useFetchWorkspaceRoles(workspaceId);
  const { choices } = useRoleChoices(workspaceId);
  const role = roles?.find((candidate) => candidate.id === roleId);
  const choice = choices?.find((candidate) => candidate.role.id === roleId);
  return { roleId, role, givable: choice?.givable ?? false, reason: choice?.reason ?? "" };
};
