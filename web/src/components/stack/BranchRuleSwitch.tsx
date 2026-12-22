import { ActionSwitch } from "@/components/action/ActionSwitch";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";

interface BranchRuleSwitchProps {
  stack: Stack;
  label: string;
  hint: string;
  pattern: string;
  checked: boolean;
  saving: boolean;
  onChange: (checked: boolean) => void;
}

// One on-off setting of a branch rule; the values the server withheld would be saved empty, so it is off limits without them.
export const BranchRuleSwitch = ({ stack, label, hint, pattern, checked, saving, onChange }: BranchRuleSwitchProps) => {
  const answer = useStackActions(stack);
  return (
    <div className="flex items-start justify-between gap-3">
      <div className="min-w-0 space-y-0.5">
        <p className="text-foreground">{label}</p>
        <SettingsHint>{hint}</SettingsHint>
      </div>
      <ActionSwitch
        permission="stacks:write"
        projectId={stack.project_id || undefined}
        answer={answer("stacks:write")}
        verb="edit branch deploy rules"
        size="sm"
        checked={checked}
        disabled={saving || !!stack.env_masked}
        onCheckedChange={onChange}
        aria-label={`${label} for ${pattern}`}
      />
    </div>
  );
};
