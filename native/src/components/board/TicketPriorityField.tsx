import { useRouter } from "expo-router";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import { View } from "react-native";
import { useCSSVariable } from "uniwind";

import { priorityLabel, ticketPriority } from "@nexul/client-core/ticketPriority";

import { ActionButton } from "@/components/action/ActionButton";
import { PriorityIcon } from "@/components/board/PriorityIcon";
import { Text } from "@/components/ui/text";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

// The ticket's priority as the button that opens the picker; a role that can't change it still reads the priority.
export const TicketPriorityField = ({ ticket }: { ticket: Ticket }) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const action = useActionState({ permission: "tickets:write", projectId: ticket.project_id });
  const priority = ticketPriority(ticket);
  const label = (
    <>
      <PriorityIcon priority={priority} />
      <Text className={cn("text-sm", priority === "" && "text-muted-foreground")}>{priorityLabel(priority)}</Text>
    </>
  );
  return (
    <>
      {action.state === "hidden" && <View className="flex-row items-center gap-2">{label}</View>}
      {action.state !== "hidden" && (
        <ActionButton
          permission="tickets:write"
          projectId={ticket.project_id}
          verb="set a ticket's priority"
          name="Change priority"
          variant="outline"
          size="sm"
          className="-my-1 min-h-11"
          aria-label={`Priority, ${priorityLabel(priority)}${action.state === "live" ? ". Change" : ""}`}
          onPress={() => router.push({ pathname: "/board/priority-picker", params: { ticketId: ticket.id } })}
        >
          {label}
          {action.state === "live" && <ChevronDown size={14} color={String(muted)} />}
        </ActionButton>
      )}
    </>
  );
};
