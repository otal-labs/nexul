import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";
import type { Integration, IntegrationFormData, NewIntegration } from "@/models/Integration";

const getIntegrationsKey = "getIntegrations";

// A removed integration stays on record for its deliveries; the list shows the ones that still work. How a delivery went
// pushes nothing, so a return to the window reads it again.
export const useFetchIntegrations = () =>
  useQuery({
    queryKey: [getIntegrationsKey],
    queryFn: async () => (await api.get<{ installs: Integration[] | null }>("/api/integrations")).data.installs ?? [],
    select: (installs) => installs.filter((i) => !i.revoked_at),
    refetchOnWindowFocus: true,
  });

// Every event this server publishes and the permission an integration needs to hear it; the catalog lists each version of each.
export const useFetchEventTopics = () =>
  useQuery({
    queryKey: ["getEventTopics"],
    queryFn: async () => (await api.get<{ catalog: { topic: string; permission?: string }[] }>("/api/events/catalog")).data.catalog,
    select: (catalog) =>
      [...new Map(catalog.flatMap(({ topic, permission }) => (permission ? [[topic, permission] as const] : [])))].map(([topic, needs]) => ({ topic, needs })).sort((a, b) => (a.topic < b.topic ? -1 : 1)),
    staleTime: Infinity,
  });

export const useCreateIntegration = () =>
  useChange({
    // Community is the tier of anything not reviewed, which a service typed in here never was.
    mutationFn: requires("integrations:write", async (input: IntegrationFormData) =>
      (await api.post<NewIntegration>("/api/integrations", { ...input, trust_tier: "community" })).data),
    refresh: [[getIntegrationsKey]],
  });

export const useSetIntegrationTopics = ({ id, topics = [] }: Integration) =>
  useChange({
    mutationFn: requires("integrations:write", async (picked: string[]) => {
      for (const topic of picked.filter((t) => !topics.includes(t))) await api.post(`/api/integrations/${id}/subscriptions`, { topic });
      for (const topic of topics.filter((t) => !picked.includes(t))) await api.delete(`/api/integrations/${id}/subscriptions/${topic}`);
    }),
    refresh: [[getIntegrationsKey]],
    done: "Events saved",
  });

// What its token may do is also what it hears, from the next event on.
export const useSetIntegrationScopes = (id: string) =>
  useChange({
    mutationFn: requires("integrations:write", async (scopes: string[]) => api.patch(`/api/integrations/${id}`, { scopes })),
    refresh: [[getIntegrationsKey]],
    done: "Permissions saved",
  });

export const useRetryIntegrationDeliveries = (id: string) =>
  useChange({
    mutationFn: requires("integrations:write", async () => api.post(`/api/integrations/${id}/deliveries/retry`)),
    refresh: [[getIntegrationsKey]],
    done: "Failed deliveries queued again",
  });

export const integrationFollower: LiveFollower = followEach(["integration.changed", "integration.permissions_changed", "integration.deliveries_retried"], (_: unknown, { client }) =>
  client.invalidateQueries({ queryKey: [getIntegrationsKey] }),
);

export const useRemoveIntegration = () =>
  useChange({
    mutationFn: requires("integrations:delete", async (id: string) => api.delete(`/api/integrations/${id}`)),
    refresh: [[getIntegrationsKey]],
    done: "Integration removed",
  });
