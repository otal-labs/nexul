import ChevronDown from "lucide-react-native/icons/chevron-down";
import type { ReactNode } from "react";
import { View } from "react-native";
import { useCSSVariable } from "uniwind";

import type { PermissionAction } from "@nexul/client-core/permissionActions";

import { ActionButton } from "@/components/action/ActionButton";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

interface TicketFieldButtonProps {
  ticket: Ticket;
  permission: PermissionAction;
  verb: string;
  name: string;
  // The field and its value as a screen reader says them, "Status, In review".
  reads: string;
  className?: string;
  onPress: () => void;
  children: ReactNode;
}

// A ticket's field as the button that opens its picker; a role that can't change it still reads the value.
export const TicketFieldButton = ({ ticket, permission, verb, name, reads, className, onPress, children }: TicketFieldButtonProps) => {
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const { state } = useActionState({ permission, projectId: ticket.project_id });
  if (state === "hidden") return <View className="flex-row items-center gap-2">{children}</View>;
  return (
    <ActionButton
      permission={permission}
      projectId={ticket.project_id}
      verb={verb}
      name={name}
      variant="outline"
      size="sm"
      className={cn("-my-1 min-h-11", className)}
      aria-label={`${reads}${state === "live" ? ". Change" : ""}`}
      onPress={onPress}
    >
      {children}
      {state === "live" && <ChevronDown size={14} color={String(muted)} />}
    </ActionButton>
  );
};
