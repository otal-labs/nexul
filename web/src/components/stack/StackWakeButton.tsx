import { SunIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { useWakeStack } from "@/hooks/StackHooks";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack, StackSleep } from "@/models/Stack";

interface StackWakeButtonProps {
  stack: Stack;
  sleep: StackSleep;
}

export const StackWakeButton = ({ stack, sleep }: StackWakeButtonProps) => {
  const wake = useWakeStack();
  const answer = useStackActions(stack);
  return (
    <ActionButton
      permission="stacks:write"
      projectId={stack.project_id || undefined}
      answer={answer("stacks:write")}
      verb="wake branch deployments"
      variant="outline"
      size="sm"
      icon={SunIcon}
      onClick={() => wake.mutate(stack.id)}
      loading={wake.isPending || !!sleep.waking}
    >
      Wake
    </ActionButton>
  );
};
