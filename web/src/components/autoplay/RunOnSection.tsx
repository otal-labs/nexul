import { useFormContext, useWatch } from "react-hook-form";

import type { AutoPlayRunOn } from "@nexul/client-core/autoPlayText";
import { personLabel } from "@nexul/client-core/person";

import { Button } from "@/components/ui/button";
import { ComposerSection, InlineSelect } from "@/components/autoplay/ComposerControls";
import { useFetchMe } from "@/hooks/AuthHooks";
import { usePerson } from "@/hooks/PeopleHooks";
import { runOnChoices, runOnLabel, type AutoPlayDraft } from "@/models/AutoPlay";

// Whose computers a person auto play lands on once saved, and the way to make that you.
const RunsAsLine = () => {
  const { setValue, formState } = useFormContext<AutoPlayDraft>();
  const [run_as, run_as_me] = useWatch<AutoPlayDraft, ["run_as", "run_as_me"]>({ name: ["run_as", "run_as_me"] });
  const { data: me } = useFetchMe();
  const person = usePerson(run_as);
  const yours = run_as_me || (me !== undefined && run_as === me.user.id);
  const text = (() => {
    if (yours) return "Runs as you, on your computers in your order.";
    if (run_as === "") return "";
    return `Runs as ${personLabel(person)}, on their computers.`;
  })();

  return (
    me && (
      <div className="flex items-center gap-2">
        {text && <p className="text-xs text-muted-foreground">{text}</p>}
        {!yours && run_as !== "" && (
          <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs text-muted-foreground" disabled={formState.disabled} onClick={() => setValue("run_as_me", true, { shouldDirty: true })}>
            Run as me
          </Button>
        )}
      </div>
    )
  );
};

const ME = "__me";

// A doc has no developer or tester and a stack has none of the three, so what is left to choose depends on the play.
export const RunOnSection = () => {
  const { setValue, formState } = useFormContext<AutoPlayDraft>();
  const [subject, run_on, moment, run_as, run_as_me] = useWatch<AutoPlayDraft, ["subject", "run_on", "moment", "run_as", "run_as_me"]>({
    name: ["subject", "run_on", "moment", "run_as", "run_as_me"],
  });
  const nobody = run_on === "person" && run_as === "" && !run_as_me;

  return (
    <ComposerSection title="Runs as">
      <div className="flex flex-wrap items-center gap-2">
      <InlineSelect
        label="Runs as"
        value={nobody ? "" : run_on}
        placeholder="Pick who it runs as"
        options={[
          ...(nobody ? [{ value: ME, label: "Run as me" }] : []),
          ...runOnChoices(subject, moment).map((value) => ({ value, label: runOnLabel(value, subject, moment) })),
        ]}
        onChange={(value) => {
          if (value === ME) {
            setValue("run_on", "person", { shouldDirty: true });
            setValue("run_as_me", true, { shouldDirty: true });
            return;
          }
          setValue("run_on", value as AutoPlayRunOn, { shouldDirty: true });
        }}
        disabled={formState.disabled}
      />
      {run_on === "person" && <RunsAsLine />}
      </div>
    </ComposerSection>
  );
};
