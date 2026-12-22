import { useShallow } from "zustand/react/shallow";

import { useAccessDraftStore, type HeldProject } from "@/stores/accessDraftStore";
import type { AccessGrid, AccessGridSave } from "@/models/AccessGrid";
import { withHeld, type HeldList } from "@/utils/HeldListUtility";

interface ProjectListing {
  roleIds: string[];
  userIds: string[];
}

const sameSet = (a: string[], b: string[]) => a.length === b.length && a.every((id) => b.includes(id));

const apart = (a: string[], b: string[]) => a.filter((id) => !b.includes(id)).length + b.filter((id) => !a.includes(id)).length;

const flip = (ids: string[], id: string, on: boolean) => (on ? [...ids.filter((x) => x !== id), id] : ids.filter((x) => x !== id));

// The grid as ticked on screen: the held ticks over the server's rows, and the rows that differ from it.
export const useAccessDraft = (grid: AccessGrid) => {
  const draft = useAccessDraftStore(useShallow((s) => ({ projects: s.projects, channels: s.channels })));
  const { setProjects, setChannels, clearProjects, clearChannels } = useAccessDraftStore.getState();

  const serverProject = (projectId: string) => grid.projects.find((p) => p.id === projectId);
  const serverChannel = (channelId: string) => grid.channels.find((c) => c.id === channelId);

  const listing = (projectId: string): ProjectListing => {
    const held = draft.projects[projectId];
    const project = serverProject(projectId);
    return { roleIds: withHeld(held?.roleIds, project?.role_ids ?? []), userIds: withHeld(held?.userIds, project?.user_ids ?? []) };
  };
  const hidden = (channelId: string): string[] => withHeld(draft.channels[channelId], serverChannel(channelId)?.hidden_role_ids ?? []);

  const holdProject = (projectId: string, next: ProjectListing): HeldProject => ({
    roleIds: { from: serverProject(projectId)?.role_ids ?? [], to: next.roleIds },
    userIds: { from: serverProject(projectId)?.user_ids ?? [], to: next.userIds },
  });
  const holdChannel = (channelId: string, next: string[]): HeldList => ({ from: serverChannel(channelId)?.hidden_role_ids ?? [], to: next });

  const projectChanges: NonNullable<AccessGridSave["projects"]> = grid.projects
    .filter((p) => !sameSet(listing(p.id).roleIds, p.role_ids) || !sameSet(listing(p.id).userIds, p.user_ids))
    .map((p) => ({ project_id: p.id, role_ids: listing(p.id).roleIds, user_ids: listing(p.id).userIds }));
  const channelChanges: NonNullable<AccessGridSave["channels"]> = grid.channels
    .filter((c) => !sameSet(hidden(c.id), c.hidden_role_ids))
    .map((c) => ({ channel_id: c.id, hidden_role_ids: hidden(c.id) }));

  // How many boxes differ from the server: each role or person added or taken off a project, each role a channel's hiding changed.
  const projectCells = projectChanges.reduce((n, change) => {
    const p = grid.projects.find((x) => x.id === change.project_id);
    return n + apart(change.role_ids, p?.role_ids ?? []) + apart(change.user_ids, p?.user_ids ?? []);
  }, 0);
  const channelCells = channelChanges.reduce(
    (n, change) => n + apart(change.hidden_role_ids, grid.channels.find((c) => c.id === change.channel_id)?.hidden_role_ids ?? []),
    0,
  );

  return {
    listing,
    hidden,
    roleChanged: (projectId: string, roleId: string) =>
      listing(projectId).roleIds.includes(roleId) !== (serverProject(projectId)?.role_ids.includes(roleId) ?? false),
    hiddenChanged: (channelId: string, roleId: string) =>
      hidden(channelId).includes(roleId) !== (serverChannel(channelId)?.hidden_role_ids.includes(roleId) ?? false),
    projectChanges,
    channelChanges,
    projectCells,
    channelCells,
    toggleRole: (projectId: string, roleId: string) => {
      const now = listing(projectId);
      setProjects({ [projectId]: holdProject(projectId, { ...now, roleIds: flip(now.roleIds, roleId, !now.roleIds.includes(roleId)) }) });
    },
    togglePerson: (projectId: string, userId: string) => {
      const now = listing(projectId);
      setProjects({ [projectId]: holdProject(projectId, { ...now, userIds: flip(now.userIds, userId, !now.userIds.includes(userId)) }) });
    },
    setRoleOnProjects: (roleId: string, projectIds: string[], on: boolean) =>
      setProjects(Object.fromEntries(projectIds.map((id) => [id, holdProject(id, { ...listing(id), roleIds: flip(listing(id).roleIds, roleId, on) })]))),
    toggleHidden: (channelId: string, roleId: string) =>
      setChannels({ [channelId]: holdChannel(channelId, flip(hidden(channelId), roleId, !hidden(channelId).includes(roleId))) }),
    setRoleOnChannels: (roleId: string, channelIds: string[], visible: boolean) =>
      setChannels(Object.fromEntries(channelIds.map((id) => [id, holdChannel(id, flip(hidden(id), roleId, !visible))]))),
    clearProjects,
    clearChannels,
  };
};
