import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { BranchDeployRuleOverridesForm } from "@/components/stack/BranchDeployRuleOverridesForm";
import { BranchRuleSleep } from "@/components/stack/BranchRuleSleep";
import { BranchRuleSwitch } from "@/components/stack/BranchRuleSwitch";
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

  const change = (changed: Partial<BranchDeployRule>) =>
    updateStack.mutate({ ...stack, branch_deploy_rules: rules.map((r, i) => (i === index ? { ...r, ...changed } : r)) });

  // Switching the sign-in off opens the copies this rule closed at once, so it asks; on, it only closes.
  const setRequireLogin = async (require_login: boolean) => {
    const ok =
      require_login ||
      (await confirm({
        title: `Open the ${rule.pattern} previews to anyone?`,
        message: "Everyone who has the address of a copy this rule closed can open it, the ones running now included. A copy another rule closed stays closed.",
        confirmLabel: "Open to anyone",
      }));
    if (ok) change({ require_login });
  };

  // Live branch deployments stay up; only new pushes stop matching.
  const remove = async () => {
    const ok = await confirm({
      title: `Remove the ${rule.pattern} rule?`,
      message: `Pushes to matching branches stop deploying. Branch deployments already running stay until you tear them down${rule.require_login ? ", and keep asking for a sign-in" : ""}.`,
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
        <>
          <BranchRuleSwitch
            stack={stack}
            label={EXPOSE_ALL}
            hint="Each service this stack has a hostname for gets one on the copy too, named after it."
            pattern={rule.pattern}
            checked={!!rule.expose_all}
            saving={updateStack.isPending}
            onChange={(expose_all) => change({ expose_all })}
          />
          <BranchRuleSwitch
            stack={stack}
            label="Require a Nexul sign-in"
            hint="A copy opens only for people who can read this stack. Needs a proxy gateway. A page that calls its API on another hostname gets no answer there."
            pattern={rule.pattern}
            checked={!!rule.require_login}
            saving={updateStack.isPending}
            onChange={(on) => void setRequireLogin(on)}
          />
        </>
      )}
      {derivesClone(rule) && !!rule.hostname_template && (
        <BranchRuleSleep
          stack={stack}
          rule={rule}
          saving={updateStack.isPending}
          onChange={(sleep_after_minutes) => change({ sleep_after_minutes })}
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
