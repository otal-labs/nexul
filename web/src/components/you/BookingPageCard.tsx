import { Controller } from "react-hook-form";

import { errorMessage } from "@/api/client";
import { FormInput } from "@/components/FormInput";
import { InlineNotice } from "@/components/InlineNotice";
import { CopyButton } from "@/components/settings/CopyButton";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsSaveBar } from "@/components/settings/SettingsSaveBar";
import { FormSelect } from "@/components/ticket/FormSelect";
import { Switch } from "@/components/ui/switch";
import { useUpdateBookingPage } from "@/hooks/BookingHooks";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { useFetchWorkspaces } from "@/hooks/WorkspaceHooks";
import { trackSave } from "@/lib/trackSave";
import type { BookingPage } from "@/models/Booking";

const FORM_ID = "booking-page-form";

interface PageForm {
  enabled: boolean;
  slug: string;
  workspace_id: string;
  link: string;
  email: string;
}

const valuesOf = (page: BookingPage): PageForm => ({
  enabled: page.enabled,
  slug: page.slug,
  workspace_id: page.workspace_id,
  link: page.link,
  email: page.email,
});

const slugOf = (value: string) => value.toLowerCase().replace(/[^a-z0-9-]/g, "-");

export const BookingPageCard = ({ page }: { page: BookingPage }) => {
  const update = useUpdateBookingPage();
  const { data: workspaces = [] } = useFetchWorkspaces();
  const [saved, flash] = useFlash();
  const form = useRecordForm<PageForm>({ values: valuesOf(page) });
  const address = page.url.slice(0, page.url.length - page.slug.length);

  const submit = form.handleSubmit(async (data) => {
    const settle = trackSave(form);
    const next = await update.mutateAsync(data).catch(() => undefined);
    if (!next) return;
    settle(valuesOf(next));
    flash();
  });

  return (
    <SettingsCard
      id="booking-page"
      title="Booking page"
      description="A page where people outside Nexul book a call with you, no account needed. Each call lands on your calendar as a meeting."
      aside={page.enabled && <CopyButton value={page.url} label="Copy link" />}
      footer={
        <SettingsSaveBar form={FORM_ID} dirty={form.formState.isDirty} saving={form.formState.isSubmitting} saved={saved} onDiscard={() => form.reset()} />
      }
    >
      <form id={FORM_ID} onSubmit={(e) => void submit(e)}>
        <SettingsRows>
          <SettingsRow label="Online" description="Offline, the address finds nothing and booked calls stay booked." htmlFor="booking-enabled">
            <Controller
              control={form.control}
              name="enabled"
              render={({ field }) => <Switch id="booking-enabled" checked={field.value} onCheckedChange={field.onChange} />}
            />
          </SettingsRow>
          <SettingsRow label="Address" description="Share it, or link it from your website." htmlFor="booking-slug">
            <div className="w-full">
              <FormInput control={form.control} name="slug" id="booking-slug" label="Address" hideLabel leading={address.replace(/^https?:\/\//, "")} transform={slugOf} />
            </div>
          </SettingsRow>
          <SettingsRow label="Calls land in" description="The workspace whose calendar gets each booked call.">
            <div className="w-full">
              <FormSelect
                control={form.control}
                name="workspace_id"
                label="Calls land in"
                hideLabel
                placeholder="Pick a workspace"
                options={workspaces.map((w) => ({ value: w.id, label: w.name }))}
              />
            </div>
          </SettingsRow>
          <SettingsRow label="Video link" description="Every booked call takes place here." htmlFor="booking-link">
            <div className="w-full">
              <FormInput control={form.control} name="link" id="booking-link" label="Video link" hideLabel type="url" placeholder="https://meet.example.com/you" />
            </div>
          </SettingsRow>
          <SettingsRow label="Your invites" description="Where your own invite for each call goes. Empty sends you none." htmlFor="booking-email">
            <div className="w-full">
              <FormInput control={form.control} name="email" id="booking-email" label="Your invites" hideLabel type="email" placeholder="you@example.com" />
            </div>
          </SettingsRow>
        </SettingsRows>
        {!page.email_ready && (
          <InlineNotice tone="warning" title="Email isn't set up" className="mt-4">
            Calls still get booked, but nobody gets an invite. Someone who manages connectors can add Email in Settings, Connectors, and turn mail on.
          </InlineNotice>
        )}
        {update.error != null && <InlineNotice title="Couldn't save the booking page" className="mt-4">{errorMessage(update.error)}</InlineNotice>}
      </form>
    </SettingsCard>
  );
};
