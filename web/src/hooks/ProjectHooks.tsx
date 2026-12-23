import { type QueryClient, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { joinOwner } from "@nexul/client-core/gitHosts";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { getAccessGridKey } from "@/hooks/AccessGridHooks";
import { RepoRole, TestsLocation } from "@/enums/Project";
import type { DeleteImpact, Project, TicketCounts, ProjectSetup, RepoRef, SetupMark } from "@/models/Project";
import type { Repo } from "@/models/Repository";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { followEach, refetchHolding, type Live, type LiveFollower } from "@/lib/live";

export const getProjectsKey = "getProjects";
export const getProjectKey = "getProject";
const getProjectReposKey = "getProjectRepos";
const getProjectImpactKey = "getProjectImpact";
const getProjectTicketCountsKey = "getProjectTicketCounts";

// The projects of a workspace the viewer may open; Team and invitations read workspaces other than the selected one.
export const useFetchWorkspaceProjects = (workspaceId: string, enabled = true) =>
  useQuery({
    queryKey: [getProjectsKey, workspaceId],
    queryFn: async () => (await api.get<Project[]>("/api/projects", { params: { workspace_id: workspaceId } })).data,
    enabled: enabled && !!workspaceId,
  });

// Reads selectedWorkspaceId internally so the key refetches on workspace switch with no per-caller wiring.
export const useFetchProjects = (enabled = true) =>
  useFetchWorkspaceProjects(useWorkspaceStore((s) => s.selectedWorkspaceId), enabled);

export const useFetchProject = (id: string | undefined) =>
  useQuery({
    queryKey: [getProjectKey, id],
    queryFn: async () => (await api.get<Project>(`/api/projects/${id}`)).data,
    enabled: !!id,
  });

export const useFetchProjectDeleteImpact = (id: string | undefined) =>
  useQuery({
    queryKey: [getProjectImpactKey, id],
    queryFn: async () => (await api.get<DeleteImpact>(`/api/projects/${id}/impact`)).data,
    enabled: !!id,
  });

export const useFetchProjectTicketCounts = (id: string | undefined) =>
  useQuery({
    queryKey: [getProjectTicketCountsKey, id],
    queryFn: async () => (await api.get<TicketCounts>(`/api/projects/${id}/ticket-counts`)).data,
    enabled: !!id,
  });

export const useCreateProject = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:create", async ({ name, prefix, icon }: { name: string; prefix: string; icon?: string }) =>
      (
        await api.post<Project>("/api/projects", {
          name,
          prefix,
          icon,
          workspace_id: useWorkspaceStore.getState().selectedWorkspaceId,
          setup_finished: false,
        })
      ).data),
    // The creator is now listed in it, so their own access is read again before the wizard's next step asks it.
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: [getProjectsKey] }),
        client.invalidateQueries({ queryKey: [getMyRoleKey, useWorkspaceStore.getState().selectedWorkspaceId], exact: true }),
      ]);
      toast.success("Project created");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

interface SetupChangedPayload {
  project_id: string;
  workspace_id: string;
  setup: ProjectSetup;
}

// Writes a project's setup into the list the sidebar reads and the project's own read, so its nav flips in place.
const writeSetup = (client: QueryClient, { project_id, workspace_id }: SetupChangedPayload, next: (current: ProjectSetup) => ProjectSetup) => {
  client.setQueryData<Project[]>([getProjectsKey, workspace_id], (list) =>
    list?.map((p) => (p.id === project_id ? { ...p, setup: next(p.setup) } : p)),
  );
  client.setQueryData<Project>([getProjectKey, project_id], (project) => project && { ...project, setup: next(project.setup) });
};

// A frame has one audience, so it carries the finished flag and the marks but not the service, which needs stacks:read:
// those patch in at once and the reads that hold the project refetch for the rest (ADR 0143).
const followSetup = (client: QueryClient, payload: SetupChangedPayload) => {
  writeSetup(client, payload, (current) => ({ ...current, finished: payload.setup.finished, steps: payload.setup.steps }));
  return Promise.all([
    client.invalidateQueries({ queryKey: [getProjectKey, payload.project_id], exact: true }),
    refetchHolding(client, [getProjectsKey, payload.workspace_id], (list: Project[]) => list.some((p) => p.id === payload.project_id)),
  ]);
};

interface ProjectUpdatedPayload extends Pick<Project, "name" | "icon" | "prefix" | "updated_at"> {
  project_id: string;
  workspace_id: string;
  // A repository was attached or removed, or where the tests live changed.
  repositories?: boolean;
}

const projectRenamed = (client: QueryClient, { project_id, workspace_id, name, icon, prefix, updated_at }: ProjectUpdatedPayload) => {
  const renamed = (project: Project): Project => ({ ...project, name, icon, prefix, updated_at });
  client.setQueryData<Project[]>([getProjectsKey, workspace_id], (list) => list?.map((p) => (p.id === project_id ? renamed(p) : p)));
  client.setQueryData<Project>([getProjectKey, project_id], (project) => project && renamed(project));
};

interface WorkspacePlace {
  workspace_id: string;
}

const projectsMoved = ({ workspace_id }: WorkspacePlace, { client }: Live) =>
  Promise.all([
    client.invalidateQueries({ queryKey: [getProjectsKey, workspace_id], exact: true }),
    client.invalidateQueries({ queryKey: [getAccessGridKey, workspace_id] }),
  ]);

export interface SetupChangeInput {
  projectId: string;
  finished?: boolean;
  stack_id?: string;
  env_keys?: string[];
  steps?: Partial<Record<string, SetupMark>>;
}

export const useChangeProjectSetup = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("projects:write", async ({ projectId, ...change }: SetupChangeInput) =>
      (await api.put<Project>(`/api/projects/${projectId}/setup`, change)).data),
    onSuccess: (project) =>
      writeSetup(client, { project_id: project.id, workspace_id: project.workspace_id, setup: project.setup }, () => project.setup),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useRenameProject = () => {
  const client = useQueryClient();
  return useMutation({
    // icon omitted keeps the current one ("no change" server-side); "" explicitly clears it.
    mutationFn: requires("projects:write", async ({ id, name, icon }: { id: string; name: string; icon?: string }) =>
      (await api.patch<Project>(`/api/projects/${id}`, icon === undefined ? { name } : { name, icon })).data),
    onSuccess: async (_project, { id }) => {
      await Promise.all([
        client.invalidateQueries({ queryKey: [getProjectsKey] }),
        client.invalidateQueries({ queryKey: [getProjectKey, id], exact: true }),
        client.invalidateQueries({ queryKey: [getAccessGridKey] }),
      ]);
      toast.success("Project renamed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteProject = () =>
  useChange({
    mutationFn: requires("projects:delete", async (id: string) => api.delete(`/api/projects/${id}`)),
    refresh: [[getProjectsKey]],
    done: "Project removed",
  });

export const useFetchProjectRepos = (projectId: string | undefined) =>
  useQuery({
    queryKey: [getProjectReposKey, projectId],
    queryFn: async () => (await api.get<RepoRef[]>(`/api/projects/${projectId}/repos`)).data,
    enabled: !!projectId,
  });

export const useAddProjectRepo = () =>
  useChange({
    mutationFn: requires("projects:write", async ({
      projectId,
      owner,
      name,
      host = "",
    }: {
      projectId: string;
      owner: string;
      name: string;
      host?: string;
    }) => api.post(`/api/projects/${projectId}/repos`, { owner: joinOwner(owner, host), name })),
    refresh: [[getProjectReposKey], [getProjectImpactKey]],
    done: "Repository added",
  });

interface SaveTestsAnswerInput {
  projectId: string;
  testsLocation: TestsLocation;
  testsRepo: Pick<Repo, "owner" | "name"> | null;
  attached: RepoRef[];
}

// Attaching a tests repository records "separate" server-side; every other answer is recorded as it stands.
export const useSaveTestsAnswer = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ projectId, testsLocation, testsRepo, attached }: SaveTestsAnswerInput) => {
      const attach =
        testsLocation === TestsLocation.Separate &&
        testsRepo &&
        !attached.some((r) => r.owner === testsRepo.owner && r.name === testsRepo.name && r.role === RepoRole.Tests);
      if (attach) {
        await api.post(`/api/projects/${projectId}/repos`, {
          owner: testsRepo.owner,
          name: testsRepo.name,
          connector_id: "github",
          role: RepoRole.Tests,
        });
        return;
      }
      await api.put(`/api/projects/${projectId}/tests-location`, { tests_location: testsLocation });
    }),
    refresh: (_, { projectId }) => [[getProjectReposKey, projectId], [getProjectKey, projectId], [getProjectImpactKey, projectId]],
  });

export const useRemoveProjectRepo = () =>
  useChange({
    mutationFn: requires("projects:write", async ({ owner, name }: { owner: string; name: string }) =>
      api.delete(`/api/projects/repos/${encodeURIComponent(owner)}/${encodeURIComponent(name)}`)),
    refresh: [[getProjectReposKey], [getProjectImpactKey]],
    done: "Repository removed",
  });

// Only a settings list on screen holds the counts, so a ticket frame refetches nothing anywhere else.
const ticketCountsChanged = (_: unknown, { client }: { client: QueryClient }) =>
  client.invalidateQueries({ queryKey: [getProjectTicketCountsKey] });

// How much a project holds, which its settings' header and Danger zone show; read again only while one of them is open.
const projectSizeChanged = (_: unknown, { client }: { client: QueryClient }) => client.invalidateQueries({ queryKey: [getProjectImpactKey] });

const sizeAndCountsChanged = (payload: unknown, live: { client: QueryClient }) => Promise.all([ticketCountsChanged(payload, live), projectSizeChanged(payload, live)]);

export const projectFollower: LiveFollower = {
  "project.setup_changed": (payload: SetupChangedPayload, { client }) => followSetup(client, payload),
  ...followEach(["project.created", "project.reordered"], projectsMoved),
  // The frame names no project, since members who could not open it hear of it too; an open page finds out by reading.
  "project.deleted": (place: WorkspacePlace, live) =>
    Promise.all([projectsMoved(place, live), refetchHolding(live.client, [getProjectKey], (project: Project) => project.workspace_id === place.workspace_id)]),
  "project.updated": (payload: ProjectUpdatedPayload, { client }) => {
    projectRenamed(client, payload);
    return payload.repositories && Promise.all([getProjectReposKey, getProjectKey, getProjectImpactKey].map((key) => client.invalidateQueries({ queryKey: [key, payload.project_id], exact: true })));
  },
  ...followEach(["ticket.updated", "ticket.status_changed", "ticket.category_changed", "ticket.labels_changed", "ticket.merged", "ticket.unmerged"], ticketCountsChanged),
  ...followEach(["ticket.created", "ticket.project_changed", "ticket.deleted"], sizeAndCountsChanged),
  ...followEach(["doc.created", "doc.moved", "doc.trashed", "doc.restored", "doc.deleted", "service.created", "service.deleted"], projectSizeChanged),
};
