import type { Control } from "react-hook-form";

import { FormCombobox } from "@/components/FormCombobox";
import { FormInput } from "@/components/FormInput";
import { SettingsHint } from "@/components/settings/SettingsHint";
import type { RailpackFormData } from "@/components/stack/railpackForm";
import type { BuildPlan } from "@/models/Repository";
import { RAILPACK_LANGUAGES, railpackLanguage } from "@/models/Stack";

interface RailpackFieldsProps {
  control: Control<RailpackFormData>;
  // What Railpack found, shown where a field is empty.
  plan?: BuildPlan | null | undefined;
  // Whether to ask for the variables the build may read; not where the stack is deployed before it can have any.
  variables: boolean;
}

const FOUND = "Found on each build";
const languages = RAILPACK_LANGUAGES.map((l) => ({ ...l }));

// The parts of a build with no Dockerfile. An empty one is Railpack's to find, so only what a person writes is kept.
export const RailpackFields = ({ control, plan, variables }: RailpackFieldsProps) => (
  <div className="space-y-5">
    <div className="grid gap-5 sm:grid-cols-[1fr_8rem]">
      <FormCombobox control={control} name="language" label="Language" options={languages} placeholder={plan?.language ? railpackLanguage(plan.language) : FOUND} />
      <FormInput control={control} name="port" label="Port" inputMode="numeric" autoComplete="off" className="font-mono" />
    </div>
    <FormInput control={control} name="build_command" label="Build command" placeholder={plan ? (plan.build_command ?? "None") : FOUND} autoComplete="off" spellCheck={false} className="font-mono" />
    <FormInput control={control} name="start_command" label="Start command" placeholder={plan ? (plan.start_command ?? "None found, write one") : FOUND} autoComplete="off" spellCheck={false} className="font-mono" />
    {variables && (
      <div className="space-y-2">
        <FormInput control={control} name="variables" label="Variables the build may read" placeholder="None" autoComplete="off" spellCheck={false} className="font-mono" />
        <SettingsHint>Names of the stack's variables, such as NPM_TOKEN. The build reads no others.</SettingsHint>
      </div>
    )}
    <SettingsHint>Leave a field empty and Railpack fills it in on each build. The app is told its port as PORT.</SettingsHint>
  </div>
);
