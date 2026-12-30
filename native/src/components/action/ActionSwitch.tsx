import type { ActionGate } from "@nexul/client-core/actionState";

import { Switch } from "@/components/ui/switch";
import { useActionState } from "@/hooks/useActionState";
import { haptics } from "@/lib/haptics";

interface ActionSwitchProps extends ActionGate {
  label: string;
  value: boolean;
  onValueChange: (value: boolean) => void;
  disabled?: boolean;
  // The record's own workspace, when it may not be the selected one.
  workspaceId?: string | undefined;
}

// A viewer who can't flip it still sees the state, switched off from touch, with the reason as its hint when their role shows locked actions.
export const ActionSwitch = ({ permission, projectId, answer, verb, workspaceId, label, value, onValueChange, disabled = false }: ActionSwitchProps) => {
  const action = useActionState({ permission, projectId, answer, verb, workspaceId });
  return (
    <Switch
      aria-label={label}
      accessibilityHint={action.state === "locked" ? action.reason : undefined}
      checked={value}
      disabled={action.state !== "live" || disabled}
      onChange={(next) => {
        haptics.toggle();
        onValueChange(next);
      }}
    />
  );
};
