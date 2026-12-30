import { useInfiniteQuery, useMutation, useQueries, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { CatalogEntry } from "@nexul/client-core/catalog";
import { answerFor, type EntityAnswer, type EntityExplanation } from "@nexul/client-core/actionState";
import { latestDeploy } from "@nexul/client-core/deployLog";
import type { DeployStatus } from "@nexul/client-core/deployStates";
import { deployPagePath, latestDeployPath, nextDeployOffset, type DeployPage } from "@nexul/client-core/deployPages";
import type { PermissionAction } from "@nexul/client-core/permissionActions";
import { requires } from "@nexul/client-core/requires";
import type { OwnershipView } from "@nexul/client-core/stackOwnership";
import type { StackStats } from "@nexul/client-core/stackStats";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { only, type Parts } from "@/lib/keptParts";
import { defineQuery } from "@/lib/liveQuery";
import { deployTitle, type Container, type Deploy, type Stack } from "@/models/Stack";
import type { StackChecks } from "@/models/StackCheck";

export const getStacksKey = "getStacks";
export const getStackKey = "getStack";
export const getStackServicesKey = "getStackServices";
export const getStackExplanationKey = "getStackExplanation";
export const getStackDeploysKey = "getStackDeploys";
export const getStackChecksKey = "getStackChecks";
export const getStackStatsKey = "getStackStats";
export const getStackCatalogKey = "getStackCatalog";
export const getStackOwnershipKey = "getStackOwnership";

// Whoever may write a stack is sent the values of its variables and its rules' overrides, which nothing on the phone reads: they
// are left out as the answer lands, so not even the cache holds them.
const stackParts: Parts<Stack> = {
  id: true, project_id: true, derived_from: true, name: true, slug: true, machine: true, strategy: true, managed: true, secrets_changed: true, created_at: true, updated_at: true,
  build_source: { repo_owner: true, repo_name: true },
  runbooks: { doc_id: true, title: true, snippet: true },
  outages: { id: true, service: true, container: true, started_at: true, exit_code: true, oom: true, restart_count: true },
  degraded: { id: true, service: true, container: true, started_at: true, output: true, ended_at: true, ended_by: true },
  latest_deploy: { id: true, image: true, commit: true, status: true, created_at: true },
};
const readStack = only<Stack>(stackParts);
const readStacks = only<Stack[]>(stackParts);

// What a healthcheck last printed is a log, which is never kept.
const withoutOutput = (stack: Stack): Stack => ({ ...stack, ...(stack.degraded && { degraded: stack.degraded.map(({ output: _output, ...episode }) => episode) }) });

type DeployFrame = { id: string; status: DeployStatus; stack_id: string; created_at?: string };

// Newer than the one its row shows; an older server's list shows none, and is left to the reads per stack.
const isNewDeploy = (stacks: Stack[] | undefined, frame: DeployFrame) => {
  const stack = stacks?.some((s) => s.latest_deploy) && stacks.find((s) => s.id === frame.stack_id);
  if (!stack) return false;
  const latest = stack.latest_deploy;
  return !latest || (latest.id !== frame.id && !(frame.created_at && frame.created_at < latest.created_at));
};

// The server sends deploy.updated on every log batch: a status goes into its row, and only a new deploy, whose title the frame lacks, is read.
const followDeploy = (client: QueryClient, frame: DeployFrame) => {
  client.setQueriesData<Stack[]>({ queryKey: [getStacksKey] }, (stacks) => {
    const moved = stacks?.find((stack) => stack.latest_deploy?.id === frame.id);
    const latest = moved?.latest_deploy;
    if (!latest || latest.status === frame.status) return stacks;
    return stacks?.map((stack) => (stack === moved ? { ...stack, latest_deploy: { ...latest, status: frame.status } } : stack));
  });
  void client.invalidateQueries({ queryKey: [getStacksKey], predicate: ({ state }) => isNewDeploy(state.data as Stack[] | undefined, frame) });
};

const stacksQuery = defineQuery({
  key: getStacksKey,
  fetch: async (workspaceId: string | undefined) =>
    readStacks(await api.get<Stack[]>(`/api/stacks?workspace_id=${encodeURIComponent(workspaceId ?? "")}`)),
  // A stack carries its machine by name.
  refreshes: { "machine.updated": "all", "service.created": "all", "service.updated": "all", "service.deleted": "all", "deploy.updated": { patch: followDeploy } },
  kept: (stacks) => readStacks(stacks).map(withoutOutput),
});

export const useFetchStacks = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...stacksQuery.options(workspaceId), enabled: !!workspaceId });
};

// One answer scores every stack, so a frame that moves a rule, a stack's health or its last deploy rereads it; an owner change shows on the next foreground.
const catalogQuery = defineQuery({
  key: getStackCatalogKey,
  fetch: (workspaceId: string | undefined) =>
    api.get<CatalogEntry[]>(`/api/stacks/catalog?workspace_id=${encodeURIComponent(workspaceId ?? "")}`),
  refreshes: {
    "service.created": "all",
    "service.updated": "all",
    "service.deleted": "all",
    "service.container_stopped": "all",
    "service.container_recovered": "all",
    "service.degraded_started": "all",
    "service.degraded_ended": "all",
    "stack.error_rate_crossed": "all",
    "stack.error_rate_recovered": "all",
    "stack.checks_changed": "all",
    "stack.check_failed": "all",
    "stack.check_recovered": "all",
    "stack.check_switched_off": "all",
    "stack.runbooks_changed": "all",
    "stack.status_page_changed": "all",
    "deploy.status_changed": "all",
  },
  untilPushed: true,
  // How a repository is built can have a token typed into its command.
  kept: only<CatalogEntry[]>({
    id: true, project_id: true, name: true, machine: true, owner: true, health: true, last_deploy: true, last_deploy_hidden: true, open_tickets: true, runbooks: true, scorecard: true,
    build_source: { repo_owner: true, repo_name: true },
  }),
});

export const useFetchCatalog = () => {
  const workspaceId = useCurrentWorkspaceId();
  return useQuery({ ...catalogQuery.options(workspaceId), enabled: !!workspaceId });
};

// The read carries the stack's open outages and error-rate episode, so a service going down, coming back or turning unhealthy and the error rate crossing or recovering refetch the stack they name, and so do a change in the value of a secret it references and a runbook linked or unlinked.
export const stackQuery = defineQuery({
  key: getStackKey,
  fetch: async (id: string | undefined) => readStack(await api.get<Stack>(`/api/stacks/${id}`)),
  refreshes: {
    "machine.updated": "all",
    "service.container_stopped": { key: (p) => p.stack_id },
    "service.container_recovered": { key: (p) => p.stack_id },
    "service.degraded_started": { key: (p) => p.stack_id },
    "service.degraded_ended": { key: (p) => p.stack_id },
    "stack.error_rate_crossed": { key: (p) => p.stack_id },
    "stack.error_rate_recovered": { key: (p) => p.stack_id },
    "service.secrets_changed": { key: (p) => p.stack_id },
    "service.updated": { key: (p) => p.stack.id },
    "stack.runbooks_changed": { key: (p) => p.stack_id },
    // A folder moved or deleted puts its docs under other rules, which can close a runbook to the viewer or open one.
    "doc.folder.updated": {
      patch: (client, p) => {
        if (p.folder.parent_id !== p.previous_parent_id) void client.invalidateQueries({ queryKey: [getStackKey] });
      },
    },
    "doc.folder.deleted": "all",
  },
  kept: (stack) => withoutOutput(readStack(stack)),
});

export const useFetchStack = (id: string | undefined) => useQuery({ ...stackQuery.options(id), enabled: !!id });

// The viewer's answer per stack action, which folds in Deploy to on the stack's machine; a rule change anywhere rereads it.
const stackExplanationQuery = defineQuery({
  key: getStackExplanationKey,
  fetch: (stackId: string | undefined) => api.get<EntityExplanation>(`/api/permissions/explain?resource_type=stack&resource_id=${encodeURIComponent(stackId ?? "")}`),
  refreshes: { "access.grant.changed": "all" },
});

// An instance stack answers to its instance area and a branch deployment to its base stack, so neither is explained.
export const useStackActions = (stack: Pick<Stack, "id" | "project_id" | "derived_from"> | undefined): ((permission: PermissionAction) => EntityAnswer | undefined) => {
  const { data } = useQuery({ ...stackExplanationQuery.options(stack?.id), enabled: !!stack?.project_id && !stack.derived_from });
  return (permission) => answerFor(data, permission);
};

// Each frame names the stack, so only its checks refetch: an add or change, an episode opening or closing, a switch-off.
const stackChecksQuery = defineQuery({
  key: getStackChecksKey,
  fetch: (stackId: string | undefined) => api.get<StackChecks>(`/api/stacks/${stackId}/checks`),
  refreshes: {
    "stack.checks_changed": { key: (p) => p.stack_id },
    "stack.check_failed": { key: (p) => p.stack_id },
    "stack.check_recovered": { key: (p) => p.stack_id },
    "stack.check_switched_off": { key: (p) => p.stack_id },
  },
  kept: only<StackChecks>({ checks: { id: true, name: true, enabled: true, failing_since: true } }),
});

export const useFetchStackChecks = (stackId: string | undefined) =>
  useQuery({ ...stackChecksQuery.options(stackId), enabled: !!stackId });

// A branch deployment reads its base stack's ownership, so the screen asks by the base id, which the frame names.
const stackOwnershipQuery = defineQuery({
  key: getStackOwnershipKey,
  fetch: (stackId: string | undefined) => api.get<OwnershipView>(`/api/stacks/${stackId}/ownership`),
  // Someone gaining or losing a role can move whose week its rota is on.
  refreshes: { "stack.ownership_changed": { key: (p) => p.stack_id }, "role.updated": "all", "workspace.member.updated": "all", "workspace.member.removed": "all" },
});

export const useFetchStackOwnership = (stackId: string | undefined) =>
  useQuery({ ...stackOwnershipQuery.options(stackId), enabled: !!stackId });

// A runner's minute of samples names every stack it touched, so only those stacks' charts refetch, at every range.
const stackStatsQuery = defineQuery({
  key: getStackStatsKey,
  fetch: (stackId: string | undefined, hours: number) => api.get<StackStats>(`/api/stacks/${stackId}/stats?hours=${hours}`),
  refreshes: {
    "stack.stats_sampled": { patch: (client, p) => p.stack_ids.forEach((id) => void client.invalidateQueries({ queryKey: [getStackStatsKey, id] })) },
  },
});

export const useFetchStackStats = (stackId: string | undefined, hours: number) =>
  useQuery({ ...stackStatsQuery.options(stackId, hours), enabled: !!stackId });

const stackServicesQuery = defineQuery({
  key: getStackServicesKey,
  fetch: (stackId: string | undefined) => api.get<Container[]>(`/api/stacks/${stackId}/services`),
  refreshes: { "service.status_changed": { key: (p) => p.stack_id } },
});

export const useFetchStackServices = (stackId: string | undefined) =>
  useQuery({ ...stackServicesQuery.options(stackId), enabled: !!stackId });

// A stack's newest deploy. The server sends deploy.updated on every log batch, so only the frame's stack refetches, and
// only for a new deploy or a new status, as the web's refetchDeployHistory does.
const stackDeploysQuery = defineQuery({
  key: getStackDeploysKey,
  fetch: (stackId: string | undefined) => api.get<DeployPage<Deploy>>(latestDeployPath(stackId ?? "")),
  refreshes: {
    "deploy.updated": {
      patch: (client, { id, status, stack_id }) => {
        const queryKey = [getStackDeploysKey, stack_id];
        if (client.getQueryData<DeployPage<Deploy>>(queryKey)?.items.find((d) => d.id === id)?.status === status) return;
        void client.invalidateQueries({ queryKey });
      },
    },
  },
});

// Under the deploys key, so the frame that refetches a stack's newest deploy refetches its loaded windows too.
export const useFetchStackDeployHistory = (stackId: string | undefined) =>
  useInfiniteQuery({
    queryKey: [getStackDeploysKey, stackId, "history"],
    queryFn: ({ pageParam }) => api.get<DeployPage<Deploy>>(deployPagePath(stackId ?? "", pageParam, false)),
    initialPageParam: 0,
    getNextPageParam: (_last, pages) => nextDeployOffset(pages),
    enabled: !!stackId,
  });

// title is unset while only the catalog has said how the deploy went.
export interface LatestDeploy {
  status: DeployStatus;
  created_at: string;
  title: string | undefined;
}

export interface StackWithLatestDeploy {
  stack: Stack;
  latest: LatestDeploy | undefined;
  // Its deploys could not be read, so nothing is said about them.
  unread?: boolean;
}

const titled = (deploy: Pick<Deploy, "status" | "created_at" | "image" | "commit"> | undefined): LatestDeploy | undefined =>
  deploy && { status: deploy.status, created_at: deploy.created_at, title: deployTitle(deploy) };

// An older server's list carries no deploys, so its rows are drawn from the catalog and only the deploys' titles are read per stack, behind them.
export const useFetchStacksWithLatestDeploy = () => {
  const stacks = useFetchStacks();
  const catalog = useFetchCatalog();
  const listed = stacks.data ?? [];
  const carried = listed.some((stack) => stack.latest_deploy);
  const entries = new Map(catalog.data?.map((entry) => [entry.id, entry]));
  const results = useQueries({
    queries: listed.map(({ id }) => {
      const entry = entries.get(id);
      return { ...stackDeploysQuery.options(id), enabled: !carried && !catalog.isPending && (!entry || !!entry.last_deploy) };
    }),
  });

  const rowOf = (stack: Stack, i: number): StackWithLatestDeploy | undefined => {
    const entry = entries.get(stack.id);
    if (carried) return { stack, latest: titled(stack.latest_deploy), unread: entry?.last_deploy_hidden ?? false };
    const read = results[i];
    if (read?.data) return { stack, latest: titled(latestDeploy(read.data.items)) };
    if (entry?.last_deploy) return { stack, latest: { status: entry.last_deploy.status as DeployStatus, created_at: entry.last_deploy.at, title: undefined } };
    if (entry || read?.error) return { stack, latest: undefined, unread: !entry || (entry.last_deploy_hidden ?? false) };
    return undefined;
  };
  const rows = stacks.data?.map(rowOf);
  const data = rows?.every((row) => row !== undefined) ? rows : undefined;

  return { data, isPending: !data && !stacks.error, error: stacks.error };
};

// The runner's pre-built-image path only knows the run strategy: it removes the container and runs the image
// again. Build-from-ref stays web-only for now (ticket 11: "Redeploy behind a confirm", not a build form).
export const useDeployStack = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("deploys:write", async ({ stackId, image }: { stackId: string; image: string }) => {
      try {
        return await api.post<Deploy>("/api/deploys", { stack_id: stackId, image });
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) {
          throw new Error("A deploy is already running on this stack. Redeploy once it finishes.");
        }
        throw error;
      }
    }),
    onSuccess: async (_data, vars) => {
      void client.invalidateQueries({ queryKey: [getStacksKey] });
      await client.invalidateQueries({ queryKey: [getStackDeploysKey, vars.stackId] });
    },
  });
};
