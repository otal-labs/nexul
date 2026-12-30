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
  label: string;
  leading: ReactNode;
  // Nothing set: the glyph stands alone, and only a screen reader needs the field's name.
  unset?: boolean;
  onPress: () => void;
}

// A ticket's field as the chip that opens its picker; a role that can't change it still reads the value.
export const TicketFieldChip = ({ ticket, permission, verb, name, reads, label, leading, unset = false, onPress }: TicketFieldChipProps) => {
  const { state } = useActionState({ permission, projectId: ticket.project_id });
  return (
    <>
      {state === "hidden" && <Chip ghost={unset} leading={leading} label={label} aria-label={reads} />}
      {state !== "hidden" && (
        <ActionButton
          permission={permission}
          projectId={ticket.project_id}
          verb={verb}
          name={name}
          variant="outline"
          size="sm"
          // The touch area reaches 44pt past the chip's 32.
          hitSlop={{ top: 6, bottom: 6 }}
          className={cn("min-h-8 max-w-full shrink py-1 pl-2 pr-3", unset && "min-w-8 bg-transparent px-2")}
          aria-label={`${reads}${state === "live" ? ". Change" : ""}`}
          onPress={onPress}
        >
          {leading}
          {!unset && (
            <Text numberOfLines={1} className="shrink text-label font-medium">
              {label}
            </Text>
          )}
        </ActionButton>
      )}
    </>
  );
};
