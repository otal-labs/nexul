import { useFormContext, useWatch } from "react-hook-form";

import { type AutoPlayMoment, describeSchedule } from "@nexul/client-core/autoPlayText";
import { PLAY_STAGE_LABELS, PLAY_STAGES, type PlayStage } from "@nexul/client-core/plays";

import { Input } from "@/components/ui/input";
import { ComposerSection, InlineSelect } from "@/components/autoplay/ComposerControls";
import { MOMENT_LABELS, SUBJECT_MOMENTS, type AutoPlayDraft } from "@/models/AutoPlay";
import { looksLikeCron, validZone } from "@/models/Schedule";

const ZONES = Intl.supportedValuesOf("timeZone");

// The cron and the zone it reads in, with the schedule in plain words under them as they are typed.
const ScheduleFields = () => {
  const { register, formState } = useFormContext<AutoPlayDraft>();
  const cron = useWatch<AutoPlayDraft, "cron">({ name: "cron" });
  const zone = useWatch<AutoPlayDraft, "timezone">({ name: "timezone" });
  const fields = looksLikeCron(cron);
  const zoneOk = validZone(zone);

  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-1.5 text-sm text-muted-foreground">
        <Input
          aria-label="Schedule"
          title="minute hour day month weekday"
          placeholder="0 23 * * *"
          aria-invalid={!fields || undefined}
          spellCheck={false}
          className="technical h-8 w-36"
          disabled={formState.disabled}
          {...register("cron")}
        />
        in
        <Input
          aria-label="Timezone"
          aria-invalid={!zoneOk || undefined}
          list="auto-play-zones"
          spellCheck={false}
          className="h-8 w-52"
          disabled={formState.disabled}
          {...register("timezone")}
        />
        <datalist id="auto-play-zones">
          {ZONES.map((name) => (
            <option key={name} value={name} />
          ))}
        </datalist>
      </div>
      {fields && zoneOk && <p className="text-xs text-muted-foreground">{describeSchedule(cron, zone)}</p>}
      {!fields && <p className="text-xs text-destructive">Five fields: minute, hour, day, month, weekday. Such as 0 23 * * *</p>}
      {fields && !zoneOk && <p className="text-xs text-destructive">Not a timezone. Such as Europe/London</p>}
    </div>
  );
};

const STAGE_OPTIONS = PLAY_STAGES.map((stage) => ({ value: stage, label: PLAY_STAGE_LABELS[stage] }));

export const MomentSection = () => {
  const { setValue, formState } = useFormContext<AutoPlayDraft>();
  const subject = useWatch<AutoPlayDraft, "subject">({ name: "subject" });
  const moment = useWatch<AutoPlayDraft, "moment">({ name: "moment" });
  const stage = useWatch<AutoPlayDraft, "moment_stage">({ name: "moment_stage" });

  return (
    <ComposerSection title="When">
      <div className="flex flex-wrap items-center gap-1.5">
        <InlineSelect
          label="Moment"
          value={moment}
          options={SUBJECT_MOMENTS[subject].map((value) => ({ value, label: MOMENT_LABELS[value] }))}
          onChange={(value) => setValue("moment", value as AutoPlayMoment, { shouldDirty: true })}
          disabled={formState.disabled}
        />
        {moment === "ticket.entered_stage" && (
          <InlineSelect
            label="Stage"
            value={stage}
            options={STAGE_OPTIONS}
            onChange={(value) => setValue("moment_stage", value as PlayStage, { shouldDirty: true })}
            disabled={formState.disabled}
          />
        )}
      </div>
      {moment === "schedule" && <ScheduleFields />}
      {moment === "schedule" && (
        <p className="text-xs text-muted-foreground">Each sweep takes the tickets the conditions match, highest priority first.</p>
      )}
      {moment === "doc.changed" && (
        <p className="text-xs text-muted-foreground">Fires once edits stop for 10 minutes, never for an agent's edits.</p>
      )}
    </ComposerSection>
  );
};
