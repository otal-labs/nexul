import { useFormContext, useWatch } from "react-hook-form";

import { zoneName } from "@nexul/client-core/autoPlayText";

import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { ComposerSection, InlineSelect } from "@/components/autoplay/ComposerControls";
import { LIMIT_PRESETS, repeatLabel, type AutoPlayDraft } from "@/models/AutoPlay";
import { MAX_SWEEP_RUNS, validZone } from "@/models/Schedule";

// Whether its runs may overlap: one at a time is this auto play's own, or with a resource name, together with every auto play naming it.
const OneAtATimeField = () => {
  const { register, setValue, formState } = useFormContext<AutoPlayDraft>();
  const on = useWatch<AutoPlayDraft, "one_at_a_time">({ name: "one_at_a_time" });
  return (
    <div className="space-y-1.5">
      <ToggleGroup
        type="single"
        variant="segmented"
        size="xs"
        aria-label="Overlap"
        value={on ? "one" : "overlap"}
        disabled={!!formState.disabled}
        // Radix reports "" when the chosen side is pressed again; the choice stands.
        onValueChange={(next) => next && setValue("one_at_a_time", next === "one", { shouldDirty: true })}
      >
        <ToggleGroupItem value="overlap">Can overlap</ToggleGroupItem>
        <ToggleGroupItem value="one">One at a time</ToggleGroupItem>
      </ToggleGroup>
      {on && (
        <div className="flex flex-wrap items-center gap-1.5 text-sm text-muted-foreground">
          shared with auto plays naming
          <Input
            aria-label="Resource"
            placeholder="windows-vm"
            maxLength={40}
            spellCheck={false}
            className="technical h-8 w-40"
            disabled={formState.disabled}
            {...register("resource")}
          />
        </div>
      )}
      {on && <p className="text-xs text-muted-foreground">Auto plays naming the same resource never run side by side. Empty keeps only this one's runs apart.</p>}
    </div>
  );
};

// How much one sweep may take, and when it stops starting runs; an empty stop time runs until the tickets are done.
const SweepLimits = () => {
  const { register, formState } = useFormContext<AutoPlayDraft>();
  const zone = useWatch<AutoPlayDraft, "timezone">({ name: "timezone" });
  return (
    <>
      <div className="flex flex-wrap items-center gap-1.5 text-sm text-muted-foreground">
        At most
        <Input
          aria-label="Tickets per sweep"
          type="number"
          min={1}
          max={MAX_SWEEP_RUNS}
          className="technical h-8 w-16"
          disabled={formState.disabled}
          {...register("max_runs", { valueAsNumber: true })}
        />
        tickets a sweep
      </div>
      <div className="flex flex-wrap items-center gap-1.5 text-sm text-muted-foreground">
        Start nothing after
        <Input aria-label="Stop at" type="time" className="technical h-8 w-28" disabled={formState.disabled} {...register("stop_at")} />
        {validZone(zone) && `${zoneName(zone)} time`}
      </div>
    </>
  );
};

// How often the same ticket or doc may start it, and whether its runs go one at a time.
export const LimitsSection = () => {
  const { setValue, formState } = useFormContext<AutoPlayDraft>();
  const subject = useWatch<AutoPlayDraft, "subject">({ name: "subject" });
  const moment = useWatch<AutoPlayDraft, "moment">({ name: "moment" });
  const minutes = useWatch<AutoPlayDraft, "once_within_minutes">({ name: "once_within_minutes" });
  // A window set some other way (an agent's 2 hours) stays offered, so opening and saving never changes it.
  const choices = LIMIT_PRESETS.includes(minutes) ? LIMIT_PRESETS : [...LIMIT_PRESETS, minutes].sort((a, b) => a - b);

  return (
    <>
      {moment === "schedule" && (
        <ComposerSection title="Sweep">
          <SweepLimits />
        </ComposerSection>
      )}
      <ComposerSection title="Repeat">
        <div className="flex flex-wrap items-center gap-1.5 text-sm text-muted-foreground">
          <InlineSelect
            label="Repeat"
            value={String(minutes)}
            options={choices.map((value) => ({ value: String(value), label: repeatLabel(value) }))}
            onChange={(value) => setValue("once_within_minutes", Number(value), { shouldDirty: true })}
            disabled={formState.disabled}
          />
          {minutes > 0 && `per ${subject}`}
        </div>
      </ComposerSection>
      <ComposerSection title="Overlap">
        <OneAtATimeField />
      </ComposerSection>
    </>
  );
};
