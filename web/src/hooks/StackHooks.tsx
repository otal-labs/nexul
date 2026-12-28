import { keepPreviousData, queryOptions, useInfiniteQuery, useMutation, useQueries, useQuery, useQueryClient, type InfiniteData, type QueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { toast } from "sonner";

import type { Runbook } from "@nexul/client-core/deployStates";
import type { CatalogFilter, CatalogPage } from "@nexul/client-core/catalog";
import { latestDeploy } from "@nexul/client-core/deployLog";
import { deployPagePath, latestDeployPath, nextDeployOffset, type DeployPage } from "@nexul/client-core/deployPages";
import { requires } from "@nexul/client-core/requires";
import type { Ownership, OwnershipView } from "@nexul/client-core/stackOwnership";
import { isReferenceRefusal } from "@nexul/client-core/secretReference";
import type { StackStats } from "@nexul/client-core/stackStats";
import { pauseReads } from "@nexul/client-core/pausedReads";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { refetchDeployHistory, type DeployFrame } from "@/hooks/DeployHooks";
import { useFetchGateways } from "@/hooks/DnsHooks";
import type { ServiceTemplate } from "@/models/ServiceTemplate";
import type { Container, CreateStackInput, CreateStackResponse, Deploy, OrphanedCopies, Stack, StackRequests, StackSleep, StackWithBranches } from "@/models/Stack";
import type { StackNexulAccess, StackNexulAccessInput } from "@/models/StackNexulAccess";
import { machineNetworks, type MachineNetwork } from "@/utils/MachineNetworkUtility";
import { followEach, refetchHolding, type LiveFollower } from "@/lib/live";
import { useWorkspaceStore } from "@/stores/workspaceStore";

export const getStacksKey = "getStacks";
export const getStackKey = "getStack";
export const getStackServicesKey = "getStackServices";
export const getStackDeploysKey = "getStackDeploys";
export const getStackRequestsKey = "getStackRequests";
export const getStackStatsKey = "getStackStats";

// Counts arrive a minute at a time and no frame names them, so the card refetches on the minute while its tab is visible.
const REQUESTS_REFETCH_MS = 60_000;

// No projectId lists every project's stacks, which the workspace-wide topology canvas wires from.
export const stacksQuery = (projectId?: string) =>
  queryOptions({
    queryKey: [getStacksKey, projectId ?? "all"],
    queryFn: async () =>
      (await api.get<Stack[]>("/api/stacks", { params: projectId ? { project_id: projectId } : {} })).data,
  });

export const useFetchStacks = (projectId?: string, enabled = true) => useQuery({ ...stacksQuery(projectId), enabled });

// Under getStacksKey too, so a delete anywhere refetches it.
export const useFetchOrphanedCopies = (projectId: string) =>
  useQuery({
    queryKey: [getStacksKey, "orphaned", projectId],
    queryFn: async () =>
      (await api.get<OrphanedCopies>("/api/stacks/orphaned", { params: { project_id: projectId, limit: 100 } })).data,
  });

// Filtered and paged by the server. Under getStacksKey, so whatever refetches the stack lists refetches the catalog too.
export const useFetchCatalog = ({ query, projectId, health, failing }: CatalogFilter) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const params = { workspace_id: workspaceId, project_id: projectId, q: query.trim(), health, failing };
  return useInfiniteQuery({
    queryKey: [getStacksKey, "catalog", params],
    queryFn: async ({ pageParam, signal }) =>
      (await api.get<CatalogPage>("/api/stacks/catalog", { params: { ...params, limit: 50, offset: pageParam }, signal })).data,
    initialPageParam: 0,
    getNextPageParam: (_last, pages) => nextDeployOffset(pages),
    enabled: !!workspaceId,
    placeholderData: keepPreviousData,
  });
};

// The templates ship with the server, so one read lasts until the page is loaded again.
export const useFetchServiceTemplates = () =>
  useQuery({
    queryKey: ["getServiceTemplates"],
    queryFn: async () => (await api.get<ServiceTemplate[]>("/api/stacks/templates")).data,
    staleTime: Infinity,
  });

export const useFetchStack = (id: string | undefined) =>
  useQuery({
    queryKey: [getStackKey, id],
    queryFn: async () => (await api.get<StackWithBranches>(`/api/stacks/${id}`)).data,
    enabled: !!id,
  });

export const stackServicesQuery = (stackId: string | undefined) =>
  queryOptions({
    queryKey: [getStackServicesKey, stackId],
    queryFn: async () => (await api.get<Container[]>(`/api/stacks/${stackId}/services`)).data,
    enabled: !!stackId,
  });

export const useFetchStackServices = (stackId: string | undefined) => useQuery(stackServicesQuery(stackId));

export const useFetchStackRequests = (stackId: string | undefined) =>
  useQuery({
    queryKey: [getStackRequestsKey, stackId],
    queryFn: async () => (await api.get<StackRequests>(`/api/stacks/${stackId}/requests`)).data,
    enabled: !!stackId,
    refetchInterval: REQUESTS_REFETCH_MS,
  });

export const useFetchStackStats = (stackId: string, hours: number) =>
  useQuery({
    queryKey: [getStackStatsKey, stackId, hours],
    queryFn: async () => (await api.get<StackStats>(`/api/stacks/${stackId}/stats`, { params: { hours } })).data,
  });

// The stack's newest deploy, last healthy one and count. pollMs keeps refetching while a deploy is pending/running,
// for watchers that cannot rely on catching the live event.
export const useFetchStackDeploys = (stackId: string | undefined, pollMs?: number) =>
  useQuery({
    queryKey: [getStackDeploysKey, stackId],
    queryFn: async () => (await api.get<DeployPage<Deploy>>(latestDeployPath(stackId ?? ""))).data,
    enabled: !!stackId,
    refetchInterval: (query) => {
      if (!pollMs) return false;
      const latest = latestDeploy(query.state.data?.items);
      return latest?.status === "healthy" || latest?.status === "failed" ? false : pollMs;
    },
  });

// Under the stack's key, so a deploy frame or a deploy mutation that refetches the stack's deploys refetches this too.
export const useFetchStackDeployHistory = (stackId: string, failedOnly: boolean) =>
  useInfiniteQuery({
    queryKey: [getStackDeploysKey, stackId, "history", failedOnly],
    queryFn: async ({ pageParam }) => (await api.get<DeployPage<Deploy>>(deployPagePath(stackId, pageParam, failedOnly))).data,
    initialPageParam: 0,
    getNextPageParam: (_last, pages) => nextDeployOffset(pages),
  });

// Every field on Stack is required by the backend's full-replace PATCH (spec: no partial merge), so callers pass
// the whole record with their change applied, not a partial payload; it is refused once someone else saved over what they read.
const replaceStack = requires("stacks:write", async (stack: Stack) =>
  (await api.patch<Stack>(`/api/stacks/${stack.id}`, { ...stack, expected_updated_at: stack.updated_at })).data);

// inline: the caller shows a refused secret reference under its field, so the toast would say it twice.
export const useUpdateStack = ({ inline = false }: { inline?: boolean } = {}) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: replaceStack,
    onSuccess: async (_data, stack) => {
      await client.invalidateQueries({ queryKey: [getStackKey, stack.id] });
      await client.invalidateQueries({ queryKey: [getStacksKey] });
      toast.success("Stack updated");
    },
    onError: (error) => {
      if (inline && isReferenceRefusal(errorMessage(error))) return;
      toast.error(errorMessage(error));
    },
  });
};

// Watching is the viewer's own and rides the stack's read: the toggle flips it at once and a refused change flips it back.
export const useSetStackWatching = (stackId: string) => {
  const client = useQueryClient();
  const show = (watching: boolean) =>
    client.setQueryData<StackWithBranches>([getStackKey, stackId], (stack) => stack && { ...stack, watching });
  return useMutation({
    mutationFn: requires("stacks:read", async (watching: boolean) => {
      const url = `/api/stacks/${stackId}/watchers/me`;
      return (watching ? await api.put<{ watching: boolean }>(url) : await api.delete<{ watching: boolean }>(url)).data;
    }),
    onMutate: async (watching) => {
      const askAgain = await pauseReads(client, { queryKey: [getStackKey, stackId] });
      show(watching);
      return askAgain;
    },
    onError: (error, watching) => {
      show(!watching);
      toast.error(errorMessage(error));
    },
    onSuccess: ({ watching }) => toast.success(watching ? "Watching this stack" : "Stopped watching this stack"),
    onSettled: (_state, _error, _watching, askAgain) => askAgain?.(),
  });
};

// Linking and unlinking answer with the runbooks the viewer may open, which the stack's read then shows.
export const useSetStackRunbook = (stackId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async ({ docId, linked }: { docId: string; linked: boolean }) => {
      const runbookUrl = `/api/stacks/${stackId}/runbooks/${docId}`;
      return (linked ? await api.put<{ runbooks: Runbook[] }>(runbookUrl) : await api.delete<{ runbooks: Runbook[] }>(runbookUrl)).data;
    }),
    onSuccess: ({ runbooks }, { linked }) => {
      client.setQueryData<StackWithBranches>([getStackKey, stackId], (stack) => stack && { ...stack, runbooks });
      toast.success(linked ? "Runbook added" : "Runbook removed");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Under the stack's own key, so the stack's live frames refetch it with the stack.
const stackOwnershipKey = (stackId: string) => [getStackKey, stackId, "ownership"];

export const useFetchStackOwnership = (stackId: string, enabled: boolean) =>
  useQuery({
    queryKey: stackOwnershipKey(stackId),
    queryFn: async () => (await api.get<OwnershipView>(`/api/stacks/${stackId}/ownership`)).data,
    enabled,
  });

// Under the stack's own key too: a save and a move publish the stack's frame.
const stackNexulAccessKey = (stackId: string) => [getStackKey, stackId, "nexul-access"];

export const useFetchStackNexulAccess = (stackId: string) =>
  useQuery({
    queryKey: stackNexulAccessKey(stackId),
    queryFn: async () => (await api.get<StackNexulAccess>(`/api/stacks/${stackId}/nexul-access`)).data,
  });

export const useSaveStackNexulAccess = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (input: StackNexulAccessInput) => (await api.put<StackNexulAccess>(`/api/stacks/${stackId}/nexul-access`, input)).data),
    refresh: [stackNexulAccessKey(stackId)],
  });

export const useEndStackNexulAccess = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async () => api.delete(`/api/stacks/${stackId}/nexul-access`)),
    refresh: [stackNexulAccessKey(stackId)],
    done: "Access ended",
  });

export const useUpdateStackOwnership = (stackId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("stacks:write", async (ownership: Ownership) => (await api.put<OwnershipView>(`/api/stacks/${stackId}/ownership`, ownership)).data),
    onSuccess: (view) => {
      client.setQueryData(stackOwnershipKey(stackId), view);
      toast.success("Ownership saved");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useDeleteStack = () =>
  useChange({
    mutationFn: requires("stacks:delete", async (id: string) => api.delete(`/api/stacks/${id}`)),
    refresh: [[getStacksKey]],
    done: "Stack removed",
  });

export const useDeployStack = () =>
  useChange({
    mutationFn: requires("deploys:write", async ({ stackId, image, ref }: { stackId: string; image?: string; ref?: string }) =>
      (await api.post<Deploy>("/api/deploys", { stack_id: stackId, image, ref })).data),
    refresh: (_data, vars) => [[getStackDeploysKey, vars.stackId]],
    done: "Deploy triggered",
  });

export const useRetryDeploy = () =>
  useChange({
    mutationFn: requires("deploys:write", async (deploy: Pick<Deploy, "id" | "stack_id">) => (await api.post<Deploy>(`/api/deploys/${deploy.id}/retry`)).data),
    refresh: (_data, deploy) => [[getStackDeploysKey, deploy.stack_id]],
    done: "Retry started",
  });

// The answer says it is starting; stack.woke or stack.wake_failed refetches the stack once that is settled.
export const useWakeStack = () =>
  useChange({
    mutationFn: requires("stacks:write", async (stackId: string) => (await api.post<StackSleep>(`/api/stacks/${stackId}/wake`)).data),
    refresh: (_data, stackId) => [[getStackKey, stackId]],
  });

export const useRollbackStack = () =>
  useChange({
    mutationFn: requires("deploys:write", async (stackId: string) => (await api.post<Deploy>(`/api/stacks/${stackId}/rollback`)).data),
    refresh: (_data, stackId) => [[getStackDeploysKey, stackId]],
    done: "Rollback triggered",
  });

// Workspace-wide containers for the topology canvas: no single "all containers" endpoint exists (containers are
// listed per stack), so this fans out one request per stack once the stack list is known.
export const useFetchAllContainers = () => {
  const stacks = useFetchStacks();
  const stackIds = stacks.data?.map((s) => s.id) ?? [];
  const results = useQueries({
    queries: stackIds.map((id) => ({ ...stackServicesQuery(id), enabled: !!stacks.data })),
  });

  const isPending = stacks.isPending || results.some((r) => r.isPending);
  const error = stacks.error ?? results.find((r) => r.error)?.error ?? null;
  const data = results.every((r) => r.data) ? results.flatMap((r) => r.data ?? []) : undefined;

  return { data, isPending, error };
};

// A machine's docker networks with what runs on each and whether a gateway serves it; ownNetwork always appears.
export const useFetchMachineNetworks = (machine: string, ownNetwork: string) => {
  const stacks = useFetchStacks();
  const containers = useFetchAllContainers();
  const gateways = useFetchGateways();
  const data = useMemo<MachineNetwork[] | undefined>(() => {
    if (!stacks.data || !containers.data || !gateways.data) return undefined;
    const gatewayNetworks = new Set(gateways.data.map((g) => g.docker_network));
    return machineNetworks(stacks.data, containers.data, machine, ownNetwork, gatewayNetworks);
  }, [machine, stacks.data, containers.data, gateways.data, ownNetwork]);
  return {
    data,
    isPending: containers.isPending || gateways.isPending,
    error: containers.error ?? gateways.error,
  };
};

// quiet leaves the confirmation to a Save button that answers Saved itself.
export const useUpdateStackEnv = ({ quiet = false, inline = false }: { quiet?: boolean; inline?: boolean } = {}) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: replaceStack,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getStackKey] });
      if (!quiet) toast.success("Environment saved");
    },
    onError: (error) => {
      if (inline && isReferenceRefusal(errorMessage(error))) return;
      toast.error(errorMessage(error));
    },
  });
};

// deploy: true (plus declared/link_repository) makes this a one-call "create & deploy"; the 201 body carries the
// stack plus a `deploy` ref when that flag was set.
export const useCreateStack = () =>
  useChange({
    mutationFn: requires("stacks:write", async (input: CreateStackInput) => (await api.post<CreateStackResponse>("/api/stacks", input)).data),
    refresh: [[getStacksKey]],
    done: "Stack created",
  });

const catalogKey = [getStacksKey, "catalog"];

// Every stack list but another project's; a stack with no project is the instance's own. A stack that moved is still in its
// old project's list, which the frame doesn't name.
const refetchStackLists = (client: QueryClient, { id, project_id = "" }: { id: string; project_id?: string }) =>
  client.invalidateQueries({
    queryKey: [getStacksKey],
    predicate: ({ queryKey: [, list], state: { data } }) =>
      [project_id, "all", "orphaned", "catalog"].includes(list as string) || (Array.isArray(data) && (data as Stack[]).some((stack) => stack.id === id)),
  });

// The catalog row a deploy's frame would change: a log batch leaves the newest deploy's status as the row has it.
const catalogDeployMoved = (client: QueryClient, { stack_id, status }: DeployFrame) =>
  refetchHolding(client, catalogKey, ({ pages }: InfiniteData<CatalogPage>) =>
    pages.some(({ items }) => items.some((row) => row.id === stack_id && row.last_deploy?.status !== status)));

const runbookEdited = (client: QueryClient, docId: string) =>
  refetchHolding(client, [getStackKey], (stack: Partial<StackWithBranches>) => stack.runbooks?.some((r) => r.doc_id === docId) ?? false);

// A folder's or a doc's rules moved, which can open or close runbooks no cached stack names: each stack's own read.
const runbookAccessMoved = (client: QueryClient) => client.invalidateQueries({ queryKey: [getStackKey], predicate: ({ queryKey }) => queryKey.length === 2 });

interface FolderMovedPayload {
  folder: { parent_id: string };
  previous_parent_id: string;
}

export const stackFollower: LiveFollower = {
  // A deploy's end also ends one of the stack's Nexul tokens, and leaves the stack with other containers.
  "deploy.updated": (frame: DeployFrame, { client }) =>
    Promise.all([
      refetchDeployHistory(client, getStackDeploysKey, frame),
      catalogDeployMoved(client, frame),
      ...(frame.status === "healthy" || frame.status === "failed"
        ? [stackNexulAccessKey(frame.stack_id), [getStackServicesKey, frame.stack_id]].map((queryKey) => client.invalidateQueries({ queryKey }))
        : []),
    ]),
  "stack.watching_changed": ({ stack_id, watching }: { stack_id: string; watching: boolean }, { client }) =>
    client.setQueryData<StackWithBranches>([getStackKey, stack_id], (stack) => stack && { ...stack, watching }),
  "service.created": ({ stack }: { stack: { id: string; project_id?: string } }, { client }) => refetchStackLists(client, stack),
  // An open page of a deleted stack finds out by reading it.
  "service.deleted": (stack: { id: string; project_id?: string }, { client }) =>
    Promise.all([refetchStackLists(client, stack), client.invalidateQueries({ queryKey: [getStackKey, stack.id], exact: true })]),
  // A runbook shows its doc's opening text; a doc that leaves the stack's runbooks or comes back is stack.runbooks_changed.
  "doc.updated": ({ doc }: { doc: { id: string } }, { client }) => runbookEdited(client, doc.id),
  "doc.folder.updated": ({ folder, previous_parent_id: from }: FolderMovedPayload, { client }) => folder.parent_id !== from && runbookAccessMoved(client),
  "doc.folder.deleted": (_payload: unknown, { client }) => runbookAccessMoved(client),
  // A new minute of a machine's stacks: each named stack's open charts refetch, whichever range they show.
  "stack.stats_sampled": ({ stack_ids }: { stack_ids: string[] }, { client }) =>
    Promise.all(stack_ids.map((id) => client.invalidateQueries({ queryKey: [getStackStatsKey, id] }))),
  // The frame carries the keys and no values, so the stack's own read refetches to show a change made elsewhere.
  "service.updated": ({ stack }: { stack: { id: string; project_id?: string } }, { client }) =>
    Promise.all([refetchStackLists(client, stack), client.invalidateQueries({ queryKey: [getStackKey, stack.id] })]),
  // Somebody stopped a service by hand, or started it again: only the stack's services say so.
  "service.status_changed": ({ stack_id }: { stack_id: string }, { client }) => client.invalidateQueries({ queryKey: [getStackServicesKey, stack_id] }),
  // The stack's own read carries its open outages; the frame names the stack and the service, not the list.
  // The same read carries the open error-rate episode, so a crossing and a recovery refetch it too, and the names of
  // the secrets whose value changed since the last deploy, and the runbooks the viewer may open.
  ...followEach(["service.secrets_changed", "stack.error_rate_crossed", "stack.error_rate_recovered"], ({ stack_id }: { stack_id: string }, { client }) =>
    client.invalidateQueries({ queryKey: [getStackKey, stack_id] }),
  ),
  // The deploys' read says which push waits and for what; a deploy's own frames refetch it when what it waits for ends.
  "stack.waiting_push_changed": ({ stack_id }: { stack_id: string }, { client }) => client.invalidateQueries({ queryKey: [getStackDeploysKey, stack_id], exact: true }),
  // A stack's reads carry its machines by name.
  "machine.updated": (_payload: unknown, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getStacksKey] }), client.invalidateQueries({ queryKey: [getStackKey], predicate: (query) => query.queryKey.length === 2 })]),
  // The stack's own read says whether its machine's runner is connected.
  ...followEach(["runner.connected", "runner.disconnected"], (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getStackKey] })),
  // These a catalog row shows or is scored on too.
  ...followEach(["service.container_stopped", "service.container_recovered", "service.degraded_started", "service.degraded_ended", "stack.runbooks_changed", "stack.ownership_changed"], ({ stack_id }: { stack_id: string }, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getStackKey, stack_id] }), client.invalidateQueries({ queryKey: catalogKey })]),
  ),
  "stack.checks_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: catalogKey }),
  // A copy falling asleep or waking shows on its own page and in its base stack's list.
  ...followEach(["stack.slept", "stack.woke", "stack.wake_failed"], ({ stack_id, base_stack_id }: { stack_id: string; base_stack_id: string }, { client }) =>
    Promise.all([client.invalidateQueries({ queryKey: [getStackKey, stack_id] }), client.invalidateQueries({ queryKey: [getStackKey, base_stack_id] })]),
  ),
  // Someone gaining or losing a role can move whose week a role's rota is on, so an open ownership naming one refetches.
  // The turn itself passes on Monday with no frame; the page shows it on its next read.
  ...followEach(["role.updated", "workspace.member.updated", "workspace.member.removed"], (_payload: unknown, { client }) =>
    client.invalidateQueries({
      queryKey: [getStackKey],
      predicate: (query) => query.queryKey[2] === "ownership" && !!(query.state.data as OwnershipView | undefined)?.roles?.length,
    }),
  ),
  // An open catalog shows the rule the stack started failing.
  "stack.rule_failing": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getStacksKey, "catalog"] }),
  // A stack's rule can hide it or its deploys from whom it names, so its lists and its own reads refetch; a machine's
  // rule does the same to the instance's stacks on it.
  "access.grant.changed": ({ resource_type, resource_id }: { resource_type: string; resource_id: string }, { client }) => {
    if (resource_type === "machine") return client.invalidateQueries({ queryKey: [getStacksKey] });
    if (resource_type === "doc" || resource_type === "folder") return runbookAccessMoved(client);
    return (
      resource_type === "stack" &&
      Promise.all([
        client.invalidateQueries({ queryKey: [getStacksKey] }),
        client.invalidateQueries({ queryKey: [getStackKey, resource_id] }),
        client.invalidateQueries({ queryKey: [getStackDeploysKey, resource_id] }),
      ])
    );
  },
};
