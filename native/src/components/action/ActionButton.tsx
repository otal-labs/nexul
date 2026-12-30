import type { ReactNode } from "react";

import type { ActionGate } from "@nexul/client-core/actionState";

import { LockedActionButton } from "@/components/action/LockedActionButton";
import { Button, type ButtonProps } from "@/components/ui/button";
import { useActionState } from "@/hooks/useActionState";

interface ActionButtonProps extends Omit<ButtonProps, "children">, ActionGate {
  children: ReactNode;
  name: string;
  // The record's own workspace, when it may not be the selected one.
  workspaceId?: string | undefined;
}

export const ActionButton = ({ permission, projectId, answer, verb, workspaceId, name, children, ...props }: ActionButtonProps) => {
  const action = useActionState({ permission, projectId, answer, verb, workspaceId });
  return (
    <>
      {action.state === "live" && <Button {...props}>{children}</Button>}
      {action.state === "locked" && (
        <LockedActionButton name={name} reason={action.reason} label={props["aria-label"]} variant={props.variant} size={props.size} hitSlop={props.hitSlop} className={props.className}>
          {children}
        </LockedActionButton>
      )}
    </>
  );
};
