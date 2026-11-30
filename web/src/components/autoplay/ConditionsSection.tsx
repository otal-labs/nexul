import { useFormContext, useWatch } from "react-hook-form";

import type { AutoPlayMatch } from "@nexul/client-core/autoPlayText";

import { ComposerSection, inlineActionClass, InlineSelect, QuietIcon, RemoveIcon } from "@/components/autoplay/ComposerControls";
import { ConditionRow } from "@/components/autoplay/ConditionRow";
import { blankRule, MATCH_OPTIONS, SUBJECT_FIELDS, type AutoPlayDraft, type DraftGroup } from "@/models/AutoPlay";

interface NestedGroupEditorProps {
  index: number;
  onRemove: () => void;
}

// One indent in with its own sentence and no box; its last condition removed takes the group with it.
const NestedGroupEditor = ({ index, onRemove }: NestedGroupEditorProps) => {
  const { setValue, formState } = useFormContext<AutoPlayDraft>();
  const group = useWatch<AutoPlayDraft, `groups.${number}`>({ name: `groups.${index}` });
  const subject = useWatch<AutoPlayDraft, "subject">({ name: "subject" });
  const rules = group.rules;
  const writeRules = (next: typeof rules) => setValue(`groups.${index}.rules`, next, { shouldDirty: true });
  const removeRule = (at: number) => {
    if (rules.length === 1) {
      onRemove();
      return;
    }
    writeRules(rules.filter((_, i) => i !== at));
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center gap-1.5">
        <InlineSelect
          label="Group match"
          value={group.match}
          options={MATCH_OPTIONS}
          onChange={(match) => setValue(`groups.${index}.match`, match as AutoPlayMatch, { shouldDirty: true })}
          disabled={formState.disabled}
        />
        <p className="min-w-0 flex-1 text-sm text-muted-foreground">of these conditions must match:</p>
        {!formState.disabled && (
          <QuietIcon label="Add a condition to the group" onClick={() => writeRules([...rules, blankRule(SUBJECT_FIELDS[subject][0] ?? "project")])} />
        )}
        {!formState.disabled && <RemoveIcon label="Remove group" onClick={onRemove} />}
      </div>
      <div className="space-y-2 pl-5">
        {rules.map((_, i) => (
          <ConditionRow key={i} path={`groups.${index}.rules.${i}`} onRemove={() => removeRule(i)} />
        ))}
      </div>
    </div>
  );
};

// One level of conditions, a row each; an auto play that already has nested groups keeps its editor for them.
export const ConditionsSection = () => {
  const { setValue, formState } = useFormContext<AutoPlayDraft>();
  const groups = useWatch<AutoPlayDraft, "groups">({ name: "groups" });
  const match = useWatch<AutoPlayDraft, "match">({ name: "match" });
  const subject = useWatch<AutoPlayDraft, "subject">({ name: "subject" });
  const first = SUBJECT_FIELDS[subject][0] ?? "project";
  const write = (next: DraftGroup[]) => setValue("groups", next, { shouldDirty: true });
  const without = (at: number) => write(groups.filter((_, i) => i !== at));
  // A new condition joins the plain rows, above the nested groups.
  const addRule = () => {
    const at = groups.some((g) => g.nested) ? groups.findIndex((g) => g.nested) : groups.length;
    write([...groups.slice(0, at), { match: "all", nested: false, rules: [blankRule(first)] }, ...groups.slice(at)]);
  };

  return (
    <ComposerSection title="Only if">
      {groups.length === 0 && <p className="pt-1.5 text-sm text-muted-foreground">No conditions</p>}
      {groups.map((group, i) => (
        <div key={i}>
          {group.nested && <NestedGroupEditor index={i} onRemove={() => without(i)} />}
          {!group.nested && <ConditionRow path={`groups.${i}.rules.0`} onRemove={() => without(i)} />}
        </div>
      ))}
      {!formState.disabled && (
        <div className="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
          <button type="button" onClick={addRule} className={inlineActionClass}>
            + Add a condition
          </button>
          {groups.length > 1 && (
            <>
              <span aria-hidden>·</span>
              <InlineSelect
                label="Match"
                value={match}
                options={MATCH_OPTIONS}
                onChange={(value) => setValue("match", value as AutoPlayMatch, { shouldDirty: true })}
                className="h-6 px-1.5 text-xs"
              />
              <span>must match</span>
            </>
          )}
          {groups.length === 1 && <span>· all must match</span>}
        </div>
      )}
    </ComposerSection>
  );
};
