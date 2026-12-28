import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import type { DnsTrial } from "@nexul/client-core/dnsTrials";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import type {
  CreateGatewayFormData,
  DnsRecord,
  DnsTrialSettings,
  Exposure,
  ExposeServiceFormData,
  Gateway,
  RecordType,
  Tunnel,
  Zone,
} from "@/models/DNS";
import { getServiceDeploysKey, getServicesKey } from "@/hooks/ServiceHooks";
import { resolvesHere, type PublicAddress } from "@/models/Setup";
import type { LiveFollower } from "@/lib/live";

export const getDnsZonesKey = "dnsZones";

export const useFetchDnsZones = (enabled = true) =>
  useQuery({
    queryKey: [getDnsZonesKey],
    queryFn: async () => (await api.get<Zone[]>("/api/dns/zones")).data,
    enabled,
  });

export const useCreateInstanceRecord = () =>
  useChange({
    mutationFn: requires("dns:write", async (input: {
      zone_id: string;
      zone: string;
      type: RecordType;
      target: string;
    }) => (await api.post<DnsRecord>("/api/dns/instance-record", input)).data),
    done: "Instance record created",
  });

export const useDeleteDnsRecord = () =>
  useChange({
    mutationFn: requires("dns:delete", async ({ zoneId, recordId }: { zoneId: string; recordId: string }) => {
      await api.delete(`/api/dns/zones/${encodeURIComponent(zoneId)}/records/${encodeURIComponent(recordId)}`);
    }),
    done: "DNS record deleted",
  });

export const getDnsTunnelsKey = "dnsTunnels";

export const useFetchTunnels = (enabled = true) =>
  useQuery({
    queryKey: [getDnsTunnelsKey],
    queryFn: async () => (await api.get<Tunnel[]>("/api/dns/tunnels")).data,
    enabled,
  });

const getDnsTunnelStatusKey = "dnsTunnelStatus";

// Polls Cloudflare's connector state every few seconds until cloudflared reports in, then stops.
export const useFetchTunnelStatus = (tunnelId: string | undefined) =>
  useQuery({
    queryKey: [getDnsTunnelStatusKey, tunnelId],
    queryFn: async () => (await api.get<Tunnel>(`/api/dns/tunnels/${tunnelId}/status`)).data,
    enabled: !!tunnelId,
    refetchInterval: (query) => (query.state.data?.status === "healthy" ? false : 3000),
  });

export const useCreateTunnel = () =>
  useChange({
    mutationFn: requires("dns:write", async (input: { name: string; account_id: string }) =>
      (await api.post<Tunnel>("/api/dns/tunnels", input)).data),
    refresh: [[getDnsTunnelsKey]],
    done: "Tunnel created",
  });

export const useRouteTunnelHostname = () =>
  useChange({
    mutationFn: requires("dns:write", async (input: {
      tunnel_id: string;
      hostname: string;
      zone_id: string;
      zone: string;
      service: string;
    }) => (await api.post<Tunnel>(`/api/dns/tunnels/${encodeURIComponent(input.tunnel_id)}/route`, input)).data),
    refresh: [[getDnsTunnelsKey]],
    done: ({ left_record: left }) =>
      left ? `Hostname routed to tunnel. The DNS record of ${left} was there before Nexul and stays.` : "Hostname routed to tunnel",
  });

// left is what stayed at Cloudflare, since somebody changed it after Nexul made it.
interface Removed {
  left?: string;
}
const removedText = (done: string, left?: string) => (left ? `${done}. Left at Cloudflare: ${left}.` : done);

// The server refuses while a gateway or hostname uses the tunnel and names them; the toast shows that message.
export const useDeleteTunnel = () =>
  useChange({
    mutationFn: requires("dns:delete", async (tunnelId: string) =>
      (await api.delete<Removed>(`/api/dns/tunnels/${encodeURIComponent(tunnelId)}`)).data),
    refresh: [[getDnsTunnelsKey]],
    done: ({ left }) => removedText("Tunnel deleted", left),
  });

export const useProvisionTunnelAgent = () =>
  useChange({
    mutationFn: requires("dns:write", async (input: { tunnel_id: string; target: string; docker_network: string }) =>
      (
        await api.post<{ service_id: string }>(
          `/api/dns/tunnels/${encodeURIComponent(input.tunnel_id)}/agent`,
          input,
        )
      ).data),
    refresh: [[getDnsTunnelsKey]],
    done: "cloudflared deployed",
  });

export const useProvisionReverseProxy = () =>
  useChange({
    mutationFn: requires("dns:write", async (input: {
      target: string;
      docker_network: string;
      image?: string;
    }) => (await api.post<{ service_id: string }>("/api/dns/reverse-proxy", input)).data),
    refresh: [[getServicesKey]],
    done: "Reverse proxy deployed",
  });

export const getDnsGatewaysKey = "dnsGateways";

export const useFetchGateways = (enabled = true) =>
  useQuery({
    queryKey: [getDnsGatewaysKey],
    queryFn: async () => (await api.get<Gateway[]>("/api/dns/gateways")).data,
    enabled,
  });

export const useCreateGateway = () =>
  useChange({
    mutationFn: requires("dns:write", async (input: CreateGatewayFormData) => (await api.post<Gateway>("/api/dns/gateways", input)).data),
    refresh: [[getDnsGatewaysKey], [getDnsTrialsKey], [getServicesKey]],
    done: "Gateway created",
  });

export const useDeleteGateway = () =>
  useChange({
    mutationFn: requires("dns:delete", async (gatewayId: string) =>
      (await api.delete(`/api/dns/gateways/${encodeURIComponent(gatewayId)}`)).data),
    refresh: [[getDnsGatewaysKey]],
    done: "Gateway deleted",
  });

export const getDnsTrialsKey = "dnsTrials";

export const useFetchTrials = (enabled: boolean) =>
  useQuery({
    queryKey: [getDnsTrialsKey],
    queryFn: async () => (await api.get<DnsTrial[]>("/api/dns/trials")).data,
    enabled,
  });

export const useConfirmTrial = () =>
  useChange({
    mutationFn: requires("dns:write", async (trialId: string) =>
      (await api.post<DnsTrial>(`/api/dns/trials/${encodeURIComponent(trialId)}/confirm`)).data),
    refresh: [[getDnsTrialsKey]],
    done: "Change kept",
  });

export const useRetryTrial = () =>
  useChange({
    mutationFn: requires("dns:delete", async (trialId: string) =>
      (await api.post<DnsTrial>(`/api/dns/trials/${encodeURIComponent(trialId)}/revert`)).data),
    refresh: [[getDnsTrialsKey]],
  });

export const getDnsTrialSettingsKey = "dnsTrialSettings";

export const useFetchTrialSettings = () =>
  useQuery({
    queryKey: [getDnsTrialSettingsKey],
    queryFn: async () => (await api.get<DnsTrialSettings>("/api/dns/trial-settings")).data,
  });

// Switching off keeps every pending change, so the banner list is read again too.
export const useSetTrialSettings = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("instance:write", async (input: Pick<DnsTrialSettings, "enabled" | "window_seconds">) =>
      (await api.put<DnsTrialSettings>("/api/dns/trial-settings", input)).data),
    onSuccess: async (data) => {
      client.setQueryData([getDnsTrialSettingsKey], data);
      await client.invalidateQueries({ queryKey: [getDnsTrialsKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const getDnsExposuresKey = "dnsExposures";

export const useFetchExposures = (enabled = true) =>
  useQuery({
    queryKey: [getDnsExposuresKey],
    queryFn: async () => (await api.get<Exposure[]>("/api/dns/exposures")).data,
    enabled,
  });

export const useCreateExposure = () =>
  useChange({
    // gateway_id is optional: the backend reuses or provisions one for the target's machine when omitted (spec §7).
    mutationFn: requires("dns:write", async (input: ExposeServiceFormData & { gateway_id?: string }) =>
      (await api.post<Exposure>("/api/dns/exposures", input)).data),
    refresh: [[getDnsExposuresKey], [getDnsTrialsKey]],
    done: "Service exposed",
  });

// The wizard's reach step targets a container directly (service_id) and lets the gateway be chosen for it
// (spec §7: reuse a gateway on the target's machine, or provision one) — unlike useCreateExposure above, which
// still carries the legacy gateway_id/service pair the settings-page dialog fills in explicitly.
export const useCreateServiceExposure = () =>
  useChange({
    mutationFn: requires("dns:write", async (input: {
      hostname: string;
      service_id: string;
      port: number;
      zone_id: string;
      zone: string;
    }) => (await api.post<Exposure>("/api/dns/exposures", input)).data),
    refresh: [[getDnsExposuresKey]],
    done: "Service exposed",
  });

export const useDeleteExposure = () =>
  useChange({
    mutationFn: requires("dns:delete", async (exposureId: string) =>
      (await api.delete<Removed>(`/api/dns/exposures/${encodeURIComponent(exposureId)}`)).data),
    refresh: [[getDnsExposuresKey]],
    done: ({ left }) => removedText("Service unexposed", left),
  });

// One tunnel ticker check (ingress, record or reachable); resolves with what the server found.
export const verifyTunnelCheck = requires("dns:read", async (tunnelId: string, check: string) =>
  (
    await api.post<{ detail: string }>(`/api/dns/tunnels/${encodeURIComponent(tunnelId)}/verify`, null, {
      params: { check },
    })
  ).data.detail);

const getDnsResolveKey = "dnsResolve";

// Polls until every answer for host is this server, so the proxy's certificate request can succeed.
export const useResolveHost = (host: string, address: PublicAddress) =>
  useQuery({
    queryKey: [getDnsResolveKey, host],
    queryFn: async () => (await api.get<{ addresses: string[] }>("/api/dns/resolve", { params: { host } })).data,
    enabled: !!host,
    refetchInterval: (query) => (resolvesHere(query.state.data?.addresses, address) ? false : 5000),
  });

// Retry-safe on the server: a second call for the same domain redeploys the same gateway. Errors render inline.
export const useDeployInstanceProxy = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("dns:write", async ({ domain, email }: { domain: string; email: string }) =>
      (await api.post<{ service_id: string }>("/api/dns/instance-proxy", email ? { domain, email } : { domain })).data),
    // A retry deploys the same stack again, and the failed deploy still cached for it would read as this one's end.
    onSuccess: ({ service_id }) => client.removeQueries({ queryKey: [getServiceDeploysKey, service_id] }),
  });
};

// Each DNS list is one instance-wide read; a change refetches the list of its kind.
const refetchList = (key: string) => (_payload: unknown, { client }: { client: QueryClient }) => client.invalidateQueries({ queryKey: [key] });

export const dnsFollower: LiveFollower = {
  "dns.record_changed": refetchList(getDnsZonesKey),
  "dns.tunnel_changed": refetchList(getDnsTunnelsKey),
  "dns.gateway_changed": refetchList(getDnsGatewaysKey),
  "dns.exposure_changed": refetchList(getDnsExposuresKey),
  "dns.trial_changed": refetchList(getDnsTrialsKey),
  "dns.trial_settings_changed": refetchList(getDnsTrialSettingsKey),
};
