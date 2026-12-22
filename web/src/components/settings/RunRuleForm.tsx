import { useWatch } from "react-hook-form";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { RunRuleTryLine } from "@/components/settings/RunRuleTryLine";
import { FormSelect } from "@/components/ticket/FormSelect";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useAddRunRule } from "@/hooks/RunRuleHooks";
import { RULE_EVERY_PROJECT, RUN_RULE_KINDS, ruleProjectId, runRuleKindLabel, type RunRuleFormData } from "@/models/RunRule";

const KIND_OPTIONS = RUN_RULE_KINDS.map((value) => ({ value, label: runRuleKindLabel[value] }));

const patternHelp = {
  command: "The command's first words. * stands for any words between, so git push * master refuses git push origin master. A folder before the name doesn't count: ./deploy.sh is deploy.sh anywhere.",
  path: "A file, or a folder and everything in it: .env anywhere, or ~/.ssh.",
};

export const RunRuleForm = () => {
  const { control, onSubmit } = useFormDialogContext<RunRuleFormData>();
  const { data: projects = [] } = useFetchProjects();
  const add = useAddRunRule();
  const [kind, pattern, projectId, command] = useWatch({ control, name: ["kind", "pattern", "project_id", "try"] });

  onSubmit(async (input) => {
    await add.mutateAsync({ kind: input.kind, pattern: input.pattern, project_id: ruleProjectId(input.project_id) });
    return input;
  });

  return (
    <div className="space-y-4">
      <FormSelect control={control} name="kind" label="Refuse a" options={KIND_OPTIONS} />
      <div className="space-y-1.5">
        <FormInput
          control={control}
          name="pattern"
          id="run-rule-pattern"
          label={runRuleKindLabel[kind]}
          placeholder={kind === "command" ? "git push * master" : ".env"}
          className="technical"
          autoFocus
          autoComplete="off"
        />
        <p className="text-xs text-muted-foreground">{patternHelp[kind]}</p>
      </div>
      <FormSelect
        control={control}
        name="project_id"
        label="Project"
        options={[{ value: RULE_EVERY_PROJECT, label: "Every project" }, ...projects.map((p) => ({ value: p.id, label: p.name }))]}
      />
      <div className="space-y-1.5">
        <FormInput control={control} name="try" id="run-rule-try" label="Try a command" placeholder="git push origin master" className="technical" autoComplete="off" />
        <RunRuleTryLine input={{ project_id: ruleProjectId(projectId), command, ...(pattern.trim() !== "" && { rule: { kind, pattern } }) }} />
      </div>
    </div>
  );
};
