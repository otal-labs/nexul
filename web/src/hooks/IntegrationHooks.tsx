import { useQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type { Integration, IntegrationFormData, NewIntegration } from "@/models/Integration";

const getIntegrationsKey = "getIntegrations";

// A removed integration stays on record for its deliveries; the list shows the ones that still work.
export const useFetchIntegrations = () =>
  useQuery({
    queryKey: [getIntegrationsKey],
    queryFn: async () => (await api.get<{ installs: Integration[] | null }>("/api/integrations")).data.installs ?? [],
    select: (installs) => installs.filter((i) => !i.revoked_at),
  });

// Every event this server publishes, by name; the catalog lists each version of each.
export const useFetchEventTopics = () =>
  useQuery({
    queryKey: ["getEventTopics"],
    queryFn: async () => (await api.get<{ catalog: { topic: string }[] }>("/api/events/catalog")).data.catalog,
    select: (catalog) => [...new Set(catalog.map((entry) => entry.topic))].sort(),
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

export const useRemoveIntegration = () =>
  useChange({
    mutationFn: requires("integrations:delete", async (id: string) => api.delete(`/api/integrations/${id}`)),
    refresh: [[getIntegrationsKey]],
    done: "Integration removed",
  });
