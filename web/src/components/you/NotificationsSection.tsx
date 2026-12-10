import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { MissedMailCard } from "@/components/you/MissedMailCard";
import { ShippedDigestCard } from "@/components/you/ShippedDigestCard";
import { useFetchMailPreference } from "@/hooks/EmailHooks";

export const NotificationsSection = () => {
  const { data, isPending, error } = useFetchMailPreference();

  return (
    <>
      {isPending && (
        <SettingsCard id="missed-mail" title="Missed-item emails">
          <LoadingDisplay />
        </SettingsCard>
      )}
      {error && (
        <SettingsCard id="missed-mail" title="Missed-item emails">
          <ErrorDisplay error={error} />
        </SettingsCard>
      )}
      {data && <MissedMailCard preference={data} />}
      <ShippedDigestCard />
    </>
  );
};
