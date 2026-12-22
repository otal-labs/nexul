import { ActionSwitch } from "@/components/action/ActionSwitch";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useStackActions } from "@/hooks/useStackActions";
import type { BranchDeployRule, Stack } from "@/models/Stack";

interface BranchRuleSleepProps {
  stack: Stack;
  rule: BranchDeployRule;
  saving: boolean;
  onChange: (minutes: number) => void;
}

const SLEEP = "Sleep when idle";
const DEFAULT_MINUTES = 240;
const CHOICES = [30, 60, DEFAULT_MINUTES, 720, 1440, 4320];

const unit = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

const idleLabel = (minutes: number): string => {
  if (minutes % 1440 === 0) return unit(minutes / 1440, "day");
  if (minutes % 60 === 0) return unit(minutes / 60, "hour");
  return `${minutes} minutes`;
};

export const BranchRuleSleep = ({ stack, rule, saving, onChange }: BranchRuleSleepProps) => {
  const answer = useStackActions(stack);
  const minutes = rule.sleep_after_minutes ?? 0;
  const locked = saving || !!stack.env_masked;
  // An agent may have set a time that is not on the list.
  const choices = [...new Set([...CHOICES, ...(minutes > 0 ? [minutes] : [])])].sort((a, b) => a - b);
  return (
    <div className="flex items-start justify-between gap-3">
      <div className="min-w-0 space-y-0.5">
        <p className="text-foreground">{SLEEP}</p>
        <SettingsHint>A copy nobody has opened for a while is stopped, and starts again when someone does. Needs a proxy gateway.</SettingsHint>
        {minutes > 0 && (
          <Select value={String(minutes)} onValueChange={(v) => onChange(Number(v))} disabled={locked}>
            <SelectTrigger aria-label={`Idle time for ${rule.pattern}`} className="mt-1.5 h-7 w-fit gap-1 px-2 text-xs pointer-coarse:h-11">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {choices.map((m) => (
                <SelectItem key={m} value={String(m)}>
                  {`After ${idleLabel(m)}`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
      <ActionSwitch
        permission="stacks:write"
        projectId={stack.project_id || undefined}
        answer={answer("stacks:write")}
        verb="edit branch deploy rules"
        size="sm"
        checked={minutes > 0}
        disabled={locked}
        onCheckedChange={(on) => onChange(on ? DEFAULT_MINUTES : 0)}
        aria-label={`${SLEEP} for ${rule.pattern}`}
      />
    </div>
  );
};
