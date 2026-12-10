import { useState } from "react";
import { BellRing, Plus } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { DestinationForm } from "@/components/notifications/DestinationForm";
import { DestinationRow } from "@/components/notifications/DestinationRow";
import { NewSecretNotice } from "@/components/notifications/NewSecretNotice";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { useCreateDestination, useFetchDestinations } from "@/hooks/NotificationDestinationHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { destinationFormSchema, destinationFormValues, destinationInputOf, type DestinationFormData } from "@/models/NotificationDestination";

const DESCRIPTION =
  "Post a short line and a link to Slack, Discord or your own webhook when a deploy fails, a service goes down, the error rate trips or a play waits on an answer. Each one sends only what its owner, who last set its URL, events or project, can read.";

export const NotificationDestinationsSection = () => {
  const { data, isPending, error } = useFetchDestinations();
  const create = useCreateDestination();
  const { open } = useFormDialog();
  const [secret, setSecret] = useState<string>();

  const add = () =>
    void open<DestinationFormData>({
      title: "Add a destination",
      description: "Messages carry the stack, service or play name and a link back, never logs, ticket titles or secrets.",
      schema: destinationFormSchema(false),
      okLabel: "Add destination",
      formOptions: { defaultValues: destinationFormValues() },
      form: <DestinationForm onSave={async (form) => setSecret((await create.mutateAsync(destinationInputOf(form))).new_secret)} />,
    });

  return (
    <SettingsCard
      id="notification-destinations"
      title="Notification destinations"
      description={DESCRIPTION}
      icon={BellRing}
      footer={
        <ActionButton permission="destinations:write" verb="add notification destinations" variant="outline" icon={Plus} onClick={add}>
          Add destination
        </ActionButton>
      }
    >
      {secret && <NewSecretNotice secret={secret} />}
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && data.length === 0 && <EmptyRow flush>Nothing leaves Nexul yet. Add a destination to get alerts where your team already is.</EmptyRow>}
      {data && data.length > 0 && (
        <EnterList className={settingsListClass}>
          {data.map((d) => (
            <DestinationRow key={d.id} destination={d} onSecret={setSecret} />
          ))}
        </EnterList>
      )}
    </SettingsCard>
  );
};
