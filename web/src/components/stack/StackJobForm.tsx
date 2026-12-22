import { Controller } from "react-hook-form";

import { describeSchedule } from "@nexul/client-core/autoPlayText";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { looksLikeCron, validZone } from "@/models/Schedule";
import type { JobFormData } from "@/models/StackJob";

const ZONES = Intl.supportedValuesOf("timeZone");

interface StackJobFormProps {
  services: string[];
  onSave: (data: JobFormData, opened: JobFormData) => Promise<unknown>;
}

const fieldLabel = "text-sm font-medium";

export const StackJobForm = ({ services, onSave }: StackJobFormProps) => {
  const { control, onSubmit, watch } = useFormDialogContext<JobFormData>();
  const cron = watch("cron");
  const zone = watch("timezone");

  onSubmit(async (data, opened) => {
    await onSave(data, opened);
    return data;
  });

  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <label htmlFor="job-service" className={fieldLabel}>
          Service
        </label>
        <Controller
          control={control}
          name="service"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger id="job-service" aria-label="Service" className="font-mono" onBlur={field.onBlur}>
                <SelectValue placeholder="Pick a service" />
              </SelectTrigger>
              <SelectContent>
                {services.map((name) => (
                  <SelectItem key={name} value={name} className="font-mono">
                    {name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
      </div>
      <div className="space-y-2">
        <label htmlFor="job-command" className={fieldLabel}>
          Command
        </label>
        <Controller
          control={control}
          name="command"
          render={({ field, fieldState }) => (
            <>
              <Textarea id="job-command" rows={3} spellCheck={false} placeholder="./cleanup.sh --older-than 7d" className="font-mono" aria-invalid={!!fieldState.error} {...field} />
              {fieldState.error && (
                <p role="alert" className="text-sm text-destructive">
                  {fieldState.error.message}
                </p>
              )}
            </>
          )}
        />
      </div>
      <div className="grid grid-cols-1 gap-3 @md:grid-cols-2">
        <FormInput control={control} name="cron" id="job-cron" label="Schedule" title="minute hour day month weekday" className="font-mono" spellCheck={false} autoComplete="off" />
        <FormInput control={control} name="timezone" id="job-timezone" label="Timezone" list="job-zones" spellCheck={false} autoComplete="off" />
        <datalist id="job-zones">
          {ZONES.map((name) => (
            <option key={name} value={name} />
          ))}
        </datalist>
      </div>
      {looksLikeCron(cron) && validZone(zone) && <p className="text-xs text-muted-foreground">{describeSchedule(cron, zone)}</p>}
      <FormInput control={control} name="name" id="job-name" label="Name (optional)" autoComplete="off" data-1p-ignore />
    </div>
  );
};
