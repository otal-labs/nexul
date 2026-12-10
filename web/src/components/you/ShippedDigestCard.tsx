import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { Switch } from "@/components/ui/switch";
import { useFetchShippedDigest, useSetShippedDigest } from "@/hooks/ShippedHooks";

// Off until the person turns it on; the notice is filed by the server from what they can open, no run writes it.
export const ShippedDigestCard = () => {
  const { data, error, isPending } = useFetchShippedDigest();
  const set = useSetShippedDigest();
  return (
    <SettingsCard id="shipped-digest" title="Weekly digest">
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && (
        <SettingsRows>
          <SettingsRow
            label="What shipped"
            htmlFor="shipped-digest-on"
            description="Each Monday, one inbox item per project listing last week's finished tickets and deploys, only what you can open. Your first one is last week's."
          >
            <Switch id="shipped-digest-on" checked={data.on} disabled={set.isPending} onCheckedChange={(on) => set.mutate(on)} />
          </SettingsRow>
        </SettingsRows>
      )}
    </SettingsCard>
  );
};
