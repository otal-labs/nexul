import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Switch } from "@/components/ui/switch";
import { usePrivateNetworkTargets, useSetPrivateNetworkTargets } from "@/hooks/PrivateNetworkTargetsHooks";

// The Owner's card: off refuses this host and the private network to every webhook and destination; link-local and
// the cloud metadata service are refused either way, so the text says so.
export const PrivateNetworkTargetsSection = () => {
  const { data, isPending, error } = usePrivateNetworkTargets();
  const set = useSetPrivateNetworkTargets();
  return (
    <SettingsCard
      id="private-network-targets"
      title="Private network targets"
      description="What integration webhooks, notification destinations, git hosts and outside MCP servers may reach."
      aside={data && <SettingsStatus tone={data.enabled ? "warning" : "muted"}>{data.enabled ? "On" : "Off"}</SettingsStatus>}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && (
        <SettingsRows>
          <SettingsRow
            label="Allow private-network targets"
            htmlFor="private-network-targets-enabled"
            description={
              data.by_upgrade
                ? "On since the upgrade, for integration webhooks only: they reached this network before. Notification destinations stay public until you set this yourself."
                : data.enabled
                  ? "On: anyone who can add a webhook, a destination or an MCP server for plays can make this server reach this host and its private network. Turn it off unless something it calls lives there."
                  : "Off: posts go to public addresses only. The cloud metadata service and other link-local addresses are never reachable."
            }
          >
            <Switch
              id="private-network-targets-enabled"
              checked={data.enabled}
              disabled={set.isPending}
              onCheckedChange={(next) => set.mutate(next)}
            />
          </SettingsRow>
        </SettingsRows>
      )}
    </SettingsCard>
  );
};
