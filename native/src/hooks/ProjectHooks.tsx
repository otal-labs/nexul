import { requires } from "@nexul/client-core/requires";
import type { ProjectMailAddress } from "@nexul/client-core/projectMail";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { api } from "@/api/client";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import type { Project } from "@/models/Project";

export const getProjectsKey = "getProjects";
export const getProjectKey = "getProject";
export const getProjectMailAddressKey = "getProjectMailAddress";

const projectsQuery = defineQuery({
  key: getProjectsKey,
  fetch: (workspaceId: string | undefined) =>
    api.get<Project[]>(`/api/projects?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: {
    "project.created": { key: (p) => p.workspace_id },
    "project.updated": { key: (p) => p.workspace_id },
    "project.deleted": { key: (p) => p.workspace_id },
    "project.reordered": { key: (p) => p.workspace_id },
  },
});

export const useFetchProjects = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...projectsQuery.options(workspaceId), enabled: !!workspaceId });
};

const projectQuery = defineQuery({
  key: getProjectKey,
  fetch: (id: string | undefined) => api.get<Project>(`/api/projects/${id}`),
  refreshes: { "project.updated": { key: (p) => p.project_id } },
});

export const useFetchProject = (id: string | undefined) => useQuery({ ...projectQuery.options(id), enabled: !!id });

// True once a project this screen showed leaves the viewer's list; one it never showed stays the screen's own not found.
export const useRevokedProject = (projectId: string | undefined): boolean => {
  const { data: projects } = useFetchProjects();
  const [opened, setOpened] = useState<string>();
  const found = !!projectId && !!projects?.some((project) => project.id === projectId);
  if (found && opened !== projectId) setOpened(projectId);
  return !!projectId && !!projects && !found && opened === projectId;
};

// A frame names the project whose address changed, so a rotation on another device never leaves the old one on screen.
const projectMailAddressQuery = defineQuery({
  key: getProjectMailAddressKey,
  fetch: (projectId: string) => api.get<ProjectMailAddress>(`/api/projects/${projectId}/mail-address`),
  refreshes: { "project.mail_address_changed": { key: (p) => p.project_id } },
  kept: false,
});

export const useFetchProjectMailAddress = (projectId: string) => useQuery(projectMailAddressQuery.options(projectId));

// Turning it on makes a new address, so one that leaked stops filing tickets once turned off and on.
export const useSetProjectMailAddress = (projectId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", (enabled: boolean) => api.put<ProjectMailAddress>(`/api/projects/${projectId}/mail-address`, { enabled })),
    onSuccess: (address) => client.setQueryData([getProjectMailAddressKey, projectId], address),
  });
};
