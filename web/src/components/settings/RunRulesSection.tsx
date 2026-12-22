import { PlusIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RunRuleForm } from "@/components/settings/RunRuleForm";
import { RunRuleRow } from "@/components/settings/RunRuleRow";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsRow, SettingsRows, settingsListClass } from "@/components/settings/SettingsRow";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchRunRules } from "@/hooks/RunRuleHooks";
import { useFormDialog } from "@/hooks/useFormDialog";
import { RULE_EVERY_PROJECT, RunRuleFormSchema, type RunRuleFormData } from "@/models/RunRule";

// What a workspace takes on with its first rule, said before anyone adds one.
const LIMITS = [
  {
    label: "Not a sandbox",
    description: "Rules stop mistakes, not an attacker. The agent still runs as the computer's own user, and a script or another spelling can do what a rule refuses.",
  },
  {
    label: "Only runs Nexul starts",
    description: "Plays and agent chats. What someone does in T3 Code themselves is never checked or reported.",
  },
  {
    label: "Claude only",
    description: "While a rule covers a project, its runs on Codex and other agents don't start, and neither does one on a computer that can't be given the rules.",
  },
  {
    label: "One thread",
    description: "A run held to rules can use its own subagents, but not hand work to another T3 Code thread or schedule it for later, which nothing would check.",
  },
  {
    label: "In T3 Code",
    description: "The first such run adds a provider named Claude (Nexul rules) on its computer. It works like your own Claude, but T3 Code refuses new messages on its threads once it is deleted, so leave it there.",
  },
  {
    label: "Searches",
    description: "A path rule stops a file being opened or named. A search across a whole folder can still show lines from it, and a word such as build counts as a path only where a file of that name is.",
  },
];

export const RunRulesSection = () => {
  const { data: rules, isPending, error } = useFetchRunRules();
  const { data: projects } = useFetchProjects();
  const { open } = useFormDialog();

  const add = () =>
    void open<RunRuleFormData>({
      title: "Add a rule",
      description: "Runs that start from now on are held to it.",
      schema: RunRuleFormSchema,
      okLabel: "Add rule",
      form: <RunRuleForm />,
      formOptions: { defaultValues: { kind: "command", pattern: "", project_id: RULE_EVERY_PROJECT, try: "" } },
    });

  return (
    <>
      <SettingsCard
        id="run-rules"
        title="Rules for agents"
        description="What the runs Nexul starts may not do. Each tool call is checked on the computer before it runs; a refused one shows on the run."
        footer={
          <ActionButton permission="plays:rules" verb="change the rules for agents" variant="outline" size="sm" icon={PlusIcon} onClick={add}>
            Add rule
          </ActionButton>
        }
      >
        {isPending && <LoadingDisplay />}
        {error && <ErrorDisplay error={error} />}
        {rules && rules.length === 0 && <EmptyRow flush>No rules, so nothing is checked.</EmptyRow>}
        {rules && rules.length > 0 && (
          <EnterList className={settingsListClass}>
            {rules.map((rule) => (
              <RunRuleRow key={rule.id} rule={rule} projectName={rule.project_id === "" ? undefined : (projects?.find((p) => p.id === rule.project_id)?.name ?? "One project")} />
            ))}
          </EnterList>
        )}
      </SettingsCard>
      <SettingsCard id="run-rules-limits" title="How far a rule goes">
        <SettingsRows>
          {LIMITS.map((limit) => (
            <SettingsRow key={limit.label} label={limit.label} description={limit.description} />
          ))}
        </SettingsRows>
      </SettingsCard>
    </>
  );
};
