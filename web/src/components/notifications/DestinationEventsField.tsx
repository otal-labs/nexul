import { Controller } from "react-hook-form";

import { ALERT_EVENTS, alertEventLabel, type AlertEvent } from "@nexul/client-core/notificationDestinations";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { Checkbox } from "@/components/ui/checkbox";
import type { DestinationFormData } from "@/models/NotificationDestination";

const toggled = (events: AlertEvent[], event: AlertEvent, on: boolean) =>
  on ? [...events, event] : events.filter((e) => e !== event);

// The events a destination gets, one box each; at least one stays ticked.
export const DestinationEventsField = () => {
  const { control, formState } = useFormDialogContext<DestinationFormData>();
  const error = formState.errors.events?.message;
  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">Send these events</legend>
      <Controller
        control={control}
        name="events"
        render={({ field }) => (
          <div className="grid gap-2 sm:grid-cols-2">
            {ALERT_EVENTS.map((event) => (
              <label key={event} className="flex min-h-9 items-center gap-2 text-sm">
                <Checkbox checked={field.value.includes(event)} onCheckedChange={(on) => field.onChange(toggled(field.value, event, on === true))} />
                {alertEventLabel[event]}
              </label>
            ))}
          </div>
        )}
      />
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </fieldset>
  );
};
