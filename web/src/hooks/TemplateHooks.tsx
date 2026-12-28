import { queryOptions, useMutation, useQueries, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { hasPermission } from "@nexul/client-core/permissions";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { getInterviewTemplateKey } from "@/hooks/MemoryHooks";
import { getApplicablePlaysKey, getWorkspacePlaysKey } from "@/hooks/PlayHooks";
import { getProjectTicketTypesKey } from "@/hooks/TicketTypeHooks";
import { getWorkspacesKey, myRoleQuery, useFetchWorkspaces } from "@/hooks/WorkspaceHooks";
import type { Template, TemplateKind, TemplateLocation } from "@/models/Template";
import type { Workspace } from "@/models/Workspace";
import type { LiveFollower } from "@/lib/live";

export const getTemplatesKey = "getTemplates";
export const getTemplateKey = "getTemplate";

// Every query that shows a template's text at some layer; an instance change or a clone can move any of them.
export const TEMPLATE_QUERY_KEYS = [
  getTemplatesKey,
  getTemplateKey,
  getWorkspacesKey,
  getInterviewTemplateKey,
  getWorkspacePlaysKey,
  getApplicablePlaysKey,
  getProjectTicketTypesKey,
];

const refreshTemplates = (client: QueryClient) =>
  Promise.all(TEMPLATE_QUERY_KEYS.map((key) => client.invalidateQueries({ queryKey: [key] })));

// Open to every signed-in member: the instance templates are what every workspace starts from.
export const useFetchTemplates = () =>
  useQuery({
    queryKey: [getTemplatesKey],
    queryFn: async () => (await api.get<Template[]>("/api/templates")).data,
  });

// One template at any location; the clone dialog reads the target's before overwriting it.
export const templateQuery = (kind: TemplateKind, key: string, at: TemplateLocation) =>
  queryOptions({
    queryKey: [getTemplateKey, kind, key, at],
    queryFn: async () => (await api.get<Template>(`/api/templates/${kind}`, { params: { key, ...at } })).data,
  });

const useTemplateChange = <Input,>(request: (input: Input) => Promise<unknown>, done: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: request,
    onSuccess: async () => {
      await refreshTemplates(client);
      toast.success(done);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useSaveInstanceTemplate = () =>
  useTemplateChange(
    requires("templates:write", async ({ kind, key, body }: { kind: TemplateKind; key: string; body: string }) => api.put(`/api/templates/${kind}`, { key, body })),
    "Template saved",
  );

export const useResetInstanceTemplate = () =>
  useTemplateChange(
    requires("templates:write", async ({ kind, key }: { kind: TemplateKind; key: string }) => api.delete(`/api/templates/${kind}`, { params: { key } })),
    "Template reset to the default",
  );

// Deletes a template the instance added; workspaces holding a copy keep it.
export const useDeleteInstanceTemplate = () =>
  useTemplateChange(
    requires("templates:write", async ({ kind, key }: { kind: TemplateKind; key: string }) => api.post("/api/templates/delete", { kind, key })),
    "Template deleted",
  );

// Resets a workspace's or project's template to the instance's text.
export const useResetTemplate = () =>
  useTemplateChange(
    requires("templates:write", async ({ kind, key, at }: { kind: TemplateKind; key: string; at: TemplateLocation }) => api.post("/api/templates/reset", { kind, key, at })),
    "Reset to the instance template",
  );

// No error toast: the clone dialog shows the server's message (a missing play or ticket type) inline.
export const useCloneTemplate = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("templates:write", async (input: { kind: TemplateKind; key: string; from: TemplateLocation; to: TemplateLocation }) =>
      (await api.post<Template>("/api/templates/clone", input)).data),
    onSuccess: async (cloned) => {
      await refreshTemplates(client);
      toast.success(`Cloned into ${cloned.name}`);
    },
  });
};

// The viewer's workspaces where they hold permission; undefined until every role has answered.
export const useEditableWorkspaces = (permission: string): Workspace[] | undefined => {
  const { data: workspaces } = useFetchWorkspaces();
  const roles = useQueries({ queries: (workspaces ?? []).map((w) => myRoleQuery(w.id)) });
  if (!workspaces || roles.some((r) => r.isPending)) return undefined;
  return workspaces.filter((_, i) => hasPermission(roles[i]?.data?.permissions, permission));
};

// An instance template changes what every unedited workspace shows and what each copy is compared with.
export const templateFollower: LiveFollower = {
  "instance_template.updated": (_payload: unknown, { client }) => refreshTemplates(client),
};
