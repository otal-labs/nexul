import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { DnsTrial } from "@nexul/client-core/dnsTrials";
import { hasPermission } from "@nexul/client-core/permissions";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useFetchMe } from "@/hooks/AuthHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getDnsTrialsKey = "getDnsTrials";

// Every trial is instance-wide, so one list serves every screen; a frame names no trial worth patching in place.
const trialsQuery = defineQuery({
  key: getDnsTrialsKey,
  fetch: () => api.get<DnsTrial[]>("/api/dns/trials"),
  refreshes: { "dns.trial_changed": "all" },
});

// dns:read is an instance permission, held on the account rather than in a workspace role.
export const useFetchTrials = () => {
  const { data: me } = useFetchMe(true);
  const canRead = me?.instance_owner === true || hasPermission(me?.instance_permissions, "dns:read");
  return useQuery({ ...trialsQuery.options(), enabled: canRead });
};

// The server allows a confirm only from a person's own session; this phone's device session is one.
export const useConfirmTrial = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("dns:write", (trialId: string) => api.post<DnsTrial>(`/api/dns/trials/${encodeURIComponent(trialId)}/confirm`)),
    onSuccess: () => client.invalidateQueries({ queryKey: [getDnsTrialsKey] }),
  });
};

export const useRetryTrial = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("dns:delete", (trialId: string) => api.post<DnsTrial>(`/api/dns/trials/${encodeURIComponent(trialId)}/revert`)),
    onSuccess: () => client.invalidateQueries({ queryKey: [getDnsTrialsKey] }),
  });
};
