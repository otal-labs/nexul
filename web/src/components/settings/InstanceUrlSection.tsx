import { zodResolver } from "@hookform/resolvers/zod";

import { FormInput } from "@/components/FormInput";
import { CopyValue } from "@/components/settings/CopyValue";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { GatedSaveBar } from "@/components/settings/GatedSaveBar";
import { useUpdateSettings } from "@/hooks/AuthHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";
import { InstanceURLFormSchema, type InstanceURLFormData, type InstanceSettings } from "@/models/User";

const FORM_ID = "instance-url-form";

interface InstanceUrlSectionProps {
  settings: InstanceSettings;
}

export const InstanceUrlSection = ({ settings }: InstanceUrlSectionProps) => {
  const updateSettings = useUpdateSettings();
  const [saved, flash] = useFlash();

  const writable = useActionState({ permission: "instance:write" }).state === "live";
  const form = useRecordForm<InstanceURLFormData>({
    disabled: !writable,
    values: { instance_url: settings.instance_url },
    resolver: zodResolver(InstanceURLFormSchema),
  });

  const onSubmit = async (data: InstanceURLFormData) => {
    const settle = trackSave(form);
    try {
      await updateSettings.mutateAsync(data.instance_url);
      settle(data);
      flash();
    } catch {
      // Error is surfaced by the hook's toast; the form stays open to retry.
    }
  };

  return (
    <SettingsCard
      id="instance"
      title="Address"
      description="The one address people, computers and OAuth apps use for this instance."
      footer={
        <GatedSaveBar
          permission="instance:write"
          verb="change the instance address"
          form={FORM_ID}
          dirty={form.formState.isDirty}
          saving={form.formState.isSubmitting}
          saved={saved}
          onDiscard={() => form.reset()}
        />
      }
    >
      <form id={FORM_ID} onSubmit={form.handleSubmit(onSubmit)}>
        <SettingsRows>
          <SettingsRow
            label="Instance URL"
            description="Where people reach this instance. Changing it issues new connection tokens."
            htmlFor="instance_url"
            stacked
          >
            <div className="w-full">
              <FormInput
                control={form.control}
                name="instance_url"
                id="instance_url"
                label="Instance URL"
                hideLabel
                className="font-mono"
                placeholder="https://deploy.example.com"
              />
            </div>
          </SettingsRow>
          <SettingsRow label="OAuth callback" description="Register it as the callback of the GitHub OAuth app." stacked>
            <CopyValue value={settings.oauth_callback} label="Copy OAuth callback" />
          </SettingsRow>
        </SettingsRows>
      </form>
    </SettingsCard>
  );
};
