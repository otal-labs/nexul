import { FormProvider } from "react-hook-form";

import { errorMessage } from "@/api/client";
import { FormCombobox } from "@/components/FormCombobox";
import { InlineNotice } from "@/components/InlineNotice";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsSaveBar } from "@/components/settings/SettingsSaveBar";
import { FormSelect } from "@/components/ticket/FormSelect";
import { BookingHoursField } from "@/components/you/BookingHoursField";
import { useUpdateBookingPage } from "@/hooks/BookingHooks";
import { useFlash } from "@/hooks/useFlash";
import { useRecordForm } from "@/hooks/useRecordForm";
import { trackSave } from "@/lib/trackSave";
import {
  BUFFER_OPTIONS,
  DURATION_OPTIONS,
  NOTICE_OPTIONS,
  daysToHours,
  hoursToDays,
  minutesLabel,
  type BookingDay,
  type BookingPage,
} from "@/models/Booking";

const FORM_ID = "booking-availability-form";
const ZONES = Intl.supportedValuesOf("timeZone").map((zone) => ({ value: zone, label: zone.replaceAll("_", " ") }));

interface AvailabilityForm {
  timezone: string;
  duration: string;
  buffer: string;
  notice: string;
  days: BookingDay[];
}

const valuesOf = (page: BookingPage): AvailabilityForm => ({
  timezone: page.timezone,
  duration: String(page.duration_minutes),
  buffer: String(page.buffer_minutes),
  notice: String(page.notice_minutes),
  days: hoursToDays(page.hours),
});

// A saved value outside the menu, set over MCP, stays pickable instead of reading as blank.
const minuteOptions = (choices: number[], current: number) =>
  [...new Set([...choices, current])].sort((a, b) => a - b).map((m) => ({ value: String(m), label: minutesLabel(m) }));

export const BookingAvailabilityCard = ({ page }: { page: BookingPage }) => {
  const update = useUpdateBookingPage();
  const [saved, flash] = useFlash();
  const form = useRecordForm<AvailabilityForm>({ values: valuesOf(page) });

  const submit = form.handleSubmit(async (data) => {
    const settle = trackSave(form);
    const next = await update
      .mutateAsync({
        timezone: data.timezone,
        duration_minutes: Number(data.duration),
        buffer_minutes: Number(data.buffer),
        notice_minutes: Number(data.notice),
        hours: daysToHours(data.days),
      })
      .catch(() => undefined);
    if (!next) return;
    settle(valuesOf(next));
    flash();
  });

  return (
    <SettingsCard
      id="availability"
      title="Availability"
      description="When people can book you. Your meetings in every workspace are taken out of these hours."
      footer={
        <SettingsSaveBar form={FORM_ID} dirty={form.formState.isDirty} saving={form.formState.isSubmitting} saved={saved} onDiscard={() => form.reset()} />
      }
    >
      <FormProvider {...form}>
        <form id={FORM_ID} onSubmit={(e) => void submit(e)}>
          <SettingsRows>
            <SettingsRow label="Timezone" description="The hours below are in this zone; visitors see times in their own.">
              <div className="w-full">
                <FormCombobox control={form.control} name="timezone" label="Timezone" hideLabel options={ZONES} />
              </div>
            </SettingsRow>
            <SettingsRow label="Call length">
              <div className="w-full">
                <FormSelect control={form.control} name="duration" label="Call length" hideLabel options={minuteOptions(DURATION_OPTIONS, page.duration_minutes)} />
              </div>
            </SettingsRow>
            <SettingsRow label="Buffer" description="Kept free before and after every meeting.">
              <div className="w-full">
                <FormSelect control={form.control} name="buffer" label="Buffer" hideLabel options={minuteOptions(BUFFER_OPTIONS, page.buffer_minutes)} />
              </div>
            </SettingsRow>
            <SettingsRow label="Notice" description="How soon from now a call can be booked.">
              <div className="w-full">
                <FormSelect control={form.control} name="notice" label="Notice" hideLabel options={minuteOptions(NOTICE_OPTIONS, page.notice_minutes)} />
              </div>
            </SettingsRow>
            <SettingsRow label="Weekly hours" stacked>
              <BookingHoursField />
            </SettingsRow>
          </SettingsRows>
          {update.error != null && <InlineNotice title="Couldn't save availability" className="mt-4">{errorMessage(update.error)}</InlineNotice>}
        </form>
      </FormProvider>
    </SettingsCard>
  );
};
