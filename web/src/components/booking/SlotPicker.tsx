import { useState } from "react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { formatDay, formatTime, slotDays } from "@/models/Booking";

interface SlotPickerProps {
  slots: string[];
  timeZone: string;
  selected?: string | undefined;
  onSelect: (slot: string) => void;
}

// A strip of the days with a free slot, then the selected day's times; every time reads in the visitor's own zone.
export const SlotPicker = ({ slots, timeZone, selected, onSelect }: SlotPickerProps) => {
  const days = slotDays(slots, timeZone);
  const [picked, setPicked] = useState<string>();
  const day = days.find((d) => d.key === picked) ?? days.find((d) => selected && d.slots.includes(selected)) ?? days[0];

  if (!day) {
    return (
      <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
        No free times in the next 30 days.
      </p>
    );
  }

  return (
    <div className="space-y-5">
      {/* The end fades over trailing padding, so more days read as more, and the last one sits clear once scrolled to. */}
      <div
        role="group"
        aria-label="Days"
        className="-mx-1 flex snap-x scroll-px-1 gap-2 overflow-x-auto pt-0.5 pb-1.5 pr-10 pl-1 [mask-image:linear-gradient(to_right,black_calc(100%-2.5rem),transparent)]"
      >
        {days.map((d) => {
          const first = d.slots[0]!;
          const active = d.key === day.key;
          return (
            <button
              key={d.key}
              type="button"
              aria-pressed={active}
              onClick={() => setPicked(d.key)}
              className={cn(
                "flex min-h-14 w-15 shrink-0 snap-start flex-col items-center justify-center rounded-lg border text-center transition-colors duration-150 ease-standard",
                active ? "border-brand bg-brand/10 text-foreground" : "border-border bg-card text-muted-foreground hover:border-foreground/25 hover:text-foreground",
              )}
            >
              <span className="text-xs">{new Intl.DateTimeFormat(undefined, { timeZone, weekday: "short" }).format(new Date(first))}</span>
              <span className="text-base font-semibold tabular-nums text-foreground">
                {new Intl.DateTimeFormat(undefined, { timeZone, day: "numeric" }).format(new Date(first))}
              </span>
            </button>
          );
        })}
      </div>
      <div>
        <h2 className="mb-3 text-sm font-medium text-foreground">{formatDay(day.slots[0]!, timeZone)}</h2>
        <div role="group" aria-label="Times" className="grid grid-cols-3 gap-2">
          {day.slots.map((slot) => (
            <Button
              key={slot}
              type="button"
              variant={slot === selected ? "default" : "outline"}
              aria-pressed={slot === selected}
              className="h-11 tabular-nums"
              onClick={() => onSelect(slot)}
            >
              {formatTime(slot, timeZone)}
            </Button>
          ))}
        </div>
      </div>
    </div>
  );
};
