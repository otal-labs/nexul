import { Controller, useFormContext, useWatch } from "react-hook-form";

import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { WEEKDAYS, type BookingDay } from "@/models/Booking";

interface HoursForm {
  days: BookingDay[];
}

// Seven rows, Monday first: a switch for the day, then the hours it takes calls between.
export const BookingHoursField = () => {
  const { control, register } = useFormContext<HoursForm>();
  const days = useWatch({ control, name: "days" });

  return (
    <div className="divide-y divide-border rounded-lg border border-border">
      {WEEKDAYS.map(({ label }, i) => {
        const on = days[i]?.on ?? false;
        const more = days[i]?.more ?? [];
        return (
          <div key={label} className="flex min-h-12 flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2">
            <Controller
              control={control}
              name={`days.${i}.on`}
              render={({ field }) => (
                <label className="flex w-32 shrink-0 items-center gap-2.5 text-sm font-medium text-foreground">
                  <Switch checked={field.value} onCheckedChange={field.onChange} aria-label={`Take calls on ${label}`} />
                  {label}
                </label>
              )}
            />
            {on && (
              <div className="flex items-center gap-2">
                <Input type="time" step={300} className="h-9 w-28 tabular-nums" aria-label={`${label} from`} {...register(`days.${i}.start`)} />
                <span className="text-sm text-muted-foreground">to</span>
                <Input type="time" step={300} className="h-9 w-28 tabular-nums" aria-label={`${label} until`} {...register(`days.${i}.end`)} />
              </div>
            )}
            {on && more.length > 0 && (
              <span className="text-xs text-muted-foreground">and {more.map((w) => `${w.start} to ${w.end}`).join(", ")}</span>
            )}
            {!on && <span className="text-sm text-muted-foreground">No calls</span>}
          </div>
        );
      })}
    </div>
  );
};
