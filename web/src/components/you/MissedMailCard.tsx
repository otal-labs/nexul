
import { MAIL_LEVELS, mailLevelLabels, type MailLevel, type MailPreference } from "@nexul/client-core/mailPreference";

import { errorMessage } from "@/api/client";
import { FormInput } from "@/components/FormInput";
import { InlineNotice } from "@/components/InlineNotice";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsSaveBar } from "@/components/settings/SettingsSaveBar";
import { FormSelect } from "@/components/ticket/FormSelect";
import { useSetMailPreference } from "@/hooks/EmailHooks";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";

const FORM_ID = "missed-mail-form";

interface MailForm {
  address: string;
  level: MailLevel;
}

const valuesOf = (pref: MailPreference): MailForm => ({ address: pref.address, level: pref.level });

export const MissedMailCard = ({ preference }: { preference: MailPreference }) => {
  const save = useSetMailPreference();
  const [saved, flash] = useFlash();
  const form = useRecordForm<MailForm>({ values: valuesOf(preference) });

  const submit = form.handleSubmit(async (data) => {
    const settle = trackSave(form);
    const next = await save.mutateAsync(data).catch(() => undefined);
    if (!next) return;
    settle(valuesOf(next));
    flash();
  });

  return (
    <SettingsCard
      id="missed-mail"
      title="Missed-item emails"
      description="Inbox items still unread after 15 minutes, mailed in one batch with their titles and a link, never their text."
      footer={
        <SettingsSaveBar form={FORM_ID} dirty={form.formState.isDirty} saving={form.formState.isSubmitting} saved={saved} onDiscard={() => form.reset()} />
      }
    >
      <form id={FORM_ID} onSubmit={(e) => void submit(e)}>
        <SettingsRows>
          <SettingsRow label="Send" description="Mentions only mails when someone mentions you.">
            <div className="w-full">
              <FormSelect
                control={form.control}
                name="level"
                label="Send"
                hideLabel
                options={MAIL_LEVELS.map((level) => ({ value: level, label: mailLevelLabels[level] }))}
              />
            </div>
          </SettingsRow>
          <SettingsRow label="Address" description="Every mail carries a link that turns these off." htmlFor="missed-mail-address">
            <div className="w-full">
              <FormInput control={form.control} name="address" id="missed-mail-address" label="Address" hideLabel type="email" placeholder="alice@example.com" />
            </div>
          </SettingsRow>
        </SettingsRows>
        {!preference.mail_on && (
          <InlineNotice tone="warning" title="Mail is off on this instance" className="mt-4">
            Your choice is kept, but nothing is mailed until someone who manages connectors turns mail on in Settings, Connectors, Email.
          </InlineNotice>
        )}
        {save.error != null && <InlineNotice title="Couldn't save" className="mt-4">{errorMessage(save.error)}</InlineNotice>}
      </form>
    </SettingsCard>
  );
};
