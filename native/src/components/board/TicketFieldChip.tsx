import type { ReactNode } from "react";

import type { PermissionAction } from "@nexul/client-core/permissionActions";

import { ActionButton } from "@/components/action/ActionButton";
import { Chip } from "@/components/Chip";
import { Plus } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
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
  // Nothing set: a plus and the field's name, quiet, and only where the viewer may set it.
  unset?: boolean;
  onPress: () => void;
}

// A ticket's field as the chip that opens its picker; a role that can't change it still reads the value.
export const TicketFieldChip = ({ ticket, permission, verb, name, reads, label, leading, unset = false, onPress }: TicketFieldChipProps) => {
  const { state } = useActionState({ permission, projectId: ticket.project_id });
  return (
    <>
      {state === "hidden" && !unset && <Chip leading={leading} label={label} aria-label={reads} />}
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
          className={cn("min-h-8 max-w-full shrink py-1 pl-2 pr-3", unset && "bg-transparent")}
          aria-label={`${reads}${state === "live" ? ". Change" : ""}`}
          onPress={onPress}
        >
          {unset && <Icon as={Plus} className="size-4 text-muted-foreground" />}
          {!unset && leading}
          <Text numberOfLines={1} className={cn("shrink text-label font-medium", unset && "text-muted-foreground")}>
            {label}
          </Text>
        </ActionButton>
      )}
    </>
  );
};
