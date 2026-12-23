import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { getStackDeploysKey, getStackKey } from "@/hooks/StackHooks";
import { useChange } from "@/hooks/useChange";
import type { DeployFrame } from "@/hooks/DeployHooks";
import { followEach, type LiveFollower } from "@/lib/live";
import type { Stack } from "@/models/Stack";
import type { ConnectForm, Connected, DatabaseConnection, DatabaseDump, DatabaseRestore, DatabaseUsers, StackDatabase } from "@/models/StackDatabase";

const getStackDatabaseKey = "getStackDatabase";

// Null for a stack with no database; only a compose stack can have one, so no other asks.
export const useFetchStackDatabase = (stack: Stack | undefined) =>
  useQuery({
    queryKey: [getStackDatabaseKey, stack?.id],
    queryFn: async () => (await api.get<StackDatabase | null>(`/api/stacks/${stack?.id}/database`)).data,
    enabled: stack?.strategy === "compose" && !stack.derived_from,
  });

export const useChangeDatabase = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (input: { enabled?: boolean; keep?: number }) => (await api.patch<StackDatabase>(`/api/stacks/${stackId}/database`, input)).data),
    refresh: [[getStackDatabaseKey, stackId]],
  });

export const useBackUpDatabase = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async () => (await api.post<DatabaseDump>(`/api/stacks/${stackId}/database/dumps`)).data),
    refresh: [[getStackDatabaseKey, stackId]],
  });

export const useRestoreDatabase = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async ({ dumpId, confirm }: { dumpId: string; confirm: string }) =>
      (await api.post<DatabaseRestore>(`/api/stacks/${stackId}/database/dumps/${dumpId}/restore`, { confirm })).data,
    ),
    refresh: [[getStackDatabaseKey, stackId]],
  });

export const useRemoveDatabaseLeftover = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (name: string) => (await api.delete<StackDatabase>(`/api/stacks/${stackId}/database/leftovers/${name}`)).data),
    refresh: [[getStackDatabaseKey, stackId]],
    done: "Removed",
  });

// The strings hold the password, so they are asked for on a press and forgotten when the card goes.
export const useDatabaseConnection = (stackId: string, shown: boolean) =>
  useQuery({
    queryKey: ["getDatabaseConnection", stackId],
    queryFn: async () => (await api.get<DatabaseConnection>(`/api/stacks/${stackId}/database/connection`)).data,
    enabled: shown,
    gcTime: 0,
    staleTime: 0,
  });

export const useDatabaseUsers = (stackId: string, asked: boolean) =>
  useQuery({
    queryKey: ["getDatabaseUsers", stackId],
    queryFn: async () => (await api.get<DatabaseUsers>(`/api/stacks/${stackId}/database/users`)).data,
    enabled: asked,
    staleTime: 0,
  });

export const useConnectDatabase = (stackId: string) =>
  useChange({
    mutationFn: requires("stacks:write", async (input: ConnectForm) => (await api.post<Connected>(`/api/stacks/${stackId}/database/connect`, input)).data),
    refresh: (saved) => [[getStackKey, stackId], [getStackKey, saved.stack_id], [getStackDeploysKey, stackId]],
  });

export const stackDatabaseFollower: LiveFollower = {
  ...followEach(["stack.database_changed"], ({ stack_id }: { stack_id: string }, { client }) => client.invalidateQueries({ queryKey: [getStackDatabaseKey, stack_id] })),
  // The first deploy after a move brings the database, and its backups, to the new machine.
  "deploy.updated": ({ stack_id, status }: DeployFrame, { client }) => status === "healthy" && client.invalidateQueries({ queryKey: [getStackDatabaseKey, stack_id] }),
  // Every database's tab says whether its backups have the instance's bucket to go to.
  "instance.backup_settings_changed": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getStackDatabaseKey] }),
};
