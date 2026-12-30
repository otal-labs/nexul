import type { ReactNode } from "react";

import type { PermissionAction } from "@nexul/client-core/permissionActions";

import { ActionButton } from "@/components/action/ActionButton";
import { Chip } from "@/components/Chip";
import { Text } from "@/components/ui/text";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

interface TicketFieldChipProps {
  ticket: Ticket;
  permission: PermissionAction;
  verb: string;
  name: string;
  // The field and its value as a screen reader says them, "Status, In review".
  reads: string;
  // Left out where the glyph alone says it.
  label?: string;
  leading: ReactNode;
  onPress: () => void;
}

// A ticket's field as the chip that opens its picker; a role that can't change it still reads the value.
export const TicketFieldChip = ({ ticket, permission, verb, name, reads, label, leading, onPress }: TicketFieldChipProps) => {
  const { state } = useActionState({ permission, projectId: ticket.project_id });
  return (
    <>
      {state === "hidden" && <Chip leading={leading} label={label} aria-label={reads} />}
      {state !== "hidden" && (
        <ActionButton
          permission={permission}
          projectId={ticket.project_id}
          verb={verb}
          name={name}
          variant="outline"
          size="sm"
          // The touch area reaches 44pt past the chip's 28.
          hitSlop={{ top: 8, bottom: 8 }}
          className={cn("min-h-7 max-w-full shrink py-0.5 pl-1.5", label ? "pr-2.5" : "pr-1.5")}
          aria-label={`${reads}${state === "live" ? ". Change" : ""}`}
          onPress={onPress}
        >
          {leading}
          {!!label && (
            <Text numberOfLines={1} className="shrink text-label font-medium">
              {label}
            </Text>
          )}
        </ActionButton>
      )}
    </>
  );
};
