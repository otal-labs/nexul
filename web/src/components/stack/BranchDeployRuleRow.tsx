import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { BranchDeployRuleOverridesForm } from "@/components/stack/BranchDeployRuleOverridesForm";
import { BranchRuleSleep } from "@/components/stack/BranchRuleSleep";
import { useUpdateStack } from "@/hooks/StackHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useStackActions } from "@/hooks/useStackActions";
import { derivesClone, type BranchDeployRule, type Stack } from "@/models/Stack";

interface BranchDeployRuleRowProps {
  stack: Stack;
  rule: BranchDeployRule;
  index: number;
}

const EXPOSE_ALL = "A hostname for every exposed service";

export const BranchDeployRuleRow = ({ stack, rule, index }: BranchDeployRuleRowProps) => {
  const updateStack = useUpdateStack({ inline: true });
  const answer = useStackActions(stack);
  const [editing, setEditing] = useState(false);
  const { open: confirm } = useConfirmationDialog();
  const rules = stack.branch_deploy_rules ?? [];
  const overrideKeys = Object.keys(rule.overrides ?? {}).sort();

  // Rejects with the server's refusal, which the form shows under the field.
  const saveOverrides = async (overrides: Record<string, string>) => {
    const next: BranchDeployRule = { ...rule };
    delete next.overrides;
    if (Object.keys(overrides).length > 0) next.overrides = overrides;
    await updateStack.mutateAsync({ ...stack, branch_deploy_rules: rules.map((r, i) => (i === index ? next : r)) });
    setEditing(false);
  };

  const setExposeAll = (expose_all: boolean) =>
    updateStack.mutate({ ...stack, branch_deploy_rules: rules.map((r, i) => (i === index ? { ...r, expose_all } : r)) });

  // Live branch deployments stay up; only new pushes stop matching.
  const remove = async () => {
    const ok = await confirm({
      title: `Remove the ${rule.pattern} rule?`,
      message: "Pushes to matching branches stop deploying. Branch deployments already running stay until you tear them down.",
      confirmLabel: "Remove rule",
    });
    if (ok) updateStack.mutate({ ...stack, branch_deploy_rules: rules.filter((_, i) => i !== index) });
  };

  return (
    <li className="@container space-y-3 px-3 py-2.5 text-xs">
      <div className="flex flex-col gap-2 @sm:flex-row @sm:items-center @sm:justify-between @sm:gap-3">
        <div className="min-w-0 space-y-0.5">
          <p className="font-mono wrap-anywhere">{rule.pattern}</p>
          <p className="wrap-anywhere text-muted-foreground">
            {rule.docker_network}
            {rule.hostname_template && ` → ${rule.hostname_template}${rule.port ? `:${rule.port}` : ""}`}
          </p>
          {overrideKeys.length > 0 && (
            <p className="font-mono break-words text-muted-foreground">overrides {overrideKeys.join(", ")}</p>
          )}
        </div>
        <div className="flex shrink-0 gap-1">
          {derivesClone(rule) && !editing && (
            <ActionButton permission="stacks:write" projectId={stack.project_id || undefined} answer={answer("stacks:write")} verb="edit branch deploy rules" variant="ghost" size="sm" onClick={() => setEditing(true)}>
              Overrides
            </ActionButton>
          )}
          <ActionButton
            permission="stacks:write"
            projectId={stack.project_id || undefined}
            answer={answer("stacks:write")}
            verb="remove branch deploy rules"
            variant="ghost"
            size="sm"
            liveClassName="hover:text-destructive"
            onClick={() => void remove()}
            loading={updateStack.isPending}
          >
            Remove
          </ActionButton>
        </div>
      </div>
      {derivesClone(rule) && !!rule.hostname_template && (
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0 space-y-0.5">
            <p className="text-foreground">{EXPOSE_ALL}</p>
            <SettingsHint>Each service this stack has a hostname for gets one on the copy too, named after it.</SettingsHint>
          </div>
          <ActionSwitch
            permission="stacks:write"
            projectId={stack.project_id || undefined}
            answer={answer("stacks:write")}
            verb="edit branch deploy rules"
            size="sm"
            checked={!!rule.expose_all}
            disabled={updateStack.isPending || !!stack.env_masked}
            onCheckedChange={setExposeAll}
            aria-label={`${EXPOSE_ALL} for ${rule.pattern}`}
          />
        </div>
      )}
      {derivesClone(rule) && !!rule.hostname_template && (
        <BranchRuleSleep
          stack={stack}
          rule={rule}
          saving={updateStack.isPending}
          onChange={(sleep_after_minutes) =>
            updateStack.mutate({ ...stack, branch_deploy_rules: rules.map((r, i) => (i === index ? { ...r, sleep_after_minutes } : r)) })
          }
        />
      )}
      {editing && (
        <div className="settle-in">
          <BranchDeployRuleOverridesForm
            overrides={rule.overrides}
            saving={updateStack.isPending}
            onSave={saveOverrides}
            onCancel={() => setEditing(false)}
          />
        </div>
      )}
    </li>
  );
};
