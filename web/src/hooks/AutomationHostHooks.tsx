import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { getAutomationsKey } from "@/hooks/AutomationHooks";
import { useChange } from "@/hooks/useChange";
import { refetchHolding, type LiveFollower } from "@/lib/live";
import type { Automation } from "@/models/Automation";
import type { AutomationHost, AutomationHostEnrollment, AutomationHostEnrollmentFormData } from "@/models/AutomationHost";

export const getAutomationHostsKey = "automationHosts";

export const useFetchAutomationHosts = () =>
  useQuery({
    queryKey: [getAutomationHostsKey],
    queryFn: async () => (await api.get<AutomationHost[]>("/api/automation-hosts")).data,
  });

// The hosts that have not polled in the last minute; empty until the list loads.
export const useOfflineAutomationHostIds = (): ReadonlySet<string> => {
  const { data } = useFetchAutomationHosts();
  return useMemo(() => new Set((data ?? []).filter((host) => !host.connected).map((host) => host.id)), [data]);
};

export const useCreateAutomationHostEnrollment = () =>
  useChange({
    mutationFn: requires("machines:write", async ({ name, machine }: AutomationHostEnrollmentFormData) =>
      (await api.post<AutomationHostEnrollment>("/api/automation-hosts/enrollments", { name, machine: machine || undefined })).data),
  });

export const useRemoveAutomationHost = () =>
  useChange({
    mutationFn: requires("machines:write", async (id: string) => api.delete(`/api/automation-hosts/${id}`)),
    refresh: [[getAutomationHostsKey]],
    done: "Automations host removed",
  });

// A removed host's automations are back on the instance's own, so an open one that was on it is read again.
export const automationHostFollower: LiveFollower = {
  "automation.host_changed": ({ host_id }: { host_id: string }, { client }) =>
    Promise.all([
      client.invalidateQueries({ queryKey: [getAutomationHostsKey], exact: true }),
      refetchHolding(client, [getAutomationsKey], (list: Automation[]) => list.some((a) => a.host_id === host_id)),
      refetchHolding(client, ["getAutomation"], (automation: Automation) => automation.host_id === host_id),
    ]),
};
