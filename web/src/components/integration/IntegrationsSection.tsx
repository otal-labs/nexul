import { Webhook } from "lucide-react";

import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { IntegrationRow } from "@/components/integration/IntegrationRow";
import { NewIntegrationDialog } from "@/components/integration/NewIntegrationDialog";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { useFetchIntegrations } from "@/hooks/IntegrationHooks";

export const IntegrationsSection = () => {
  const { data, isPending, error } = useFetchIntegrations();
  return (
    <SettingsCard
      id="integrations"
      title="Integrations"
      description="Services of yours that call this instance with a token of their own and hear about its events as signed posts."
      icon={Webhook}
      footer={<NewIntegrationDialog />}
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && data.length === 0 && <EmptyRow flush>No integrations yet. Add one to get its token and signing secret.</EmptyRow>}
      {data && data.length > 0 && (
        <EnterList className={settingsListClass}>
          {data.map((integration) => (
            <IntegrationRow key={integration.id} integration={integration} />
          ))}
        </EnterList>
      )}
    </SettingsCard>
  );
};
