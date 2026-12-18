import CircleCheck from "lucide-react-native/icons/circle-check";
import Circle from "lucide-react-native/icons/circle";
import GitMerge from "lucide-react-native/icons/git-merge";
import type { LucideIcon } from "lucide-react-native";
import { Pressable } from "react-native";

import { linkedTicketKey, linkedTicketState, type LinkedTicket, type LinkedTicketState } from "@nexul/client-core/ticketLinks";

import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// The web's link marks: done is a success check, merged the merged hue, anything else a muted circle.
const MARKS: Record<LinkedTicketState, { icon: LucideIcon; color: string }> = {
  done: { icon: CircleCheck, color: "text-success" },
  merged: { icon: GitMerge, color: "text-merged" },
  waiting: { icon: Circle, color: "text-muted-foreground" },
  open: { icon: Circle, color: "text-muted-foreground" },
};

interface LinkedTicketRowProps {
  ticket: LinkedTicket;
  first: boolean;
  onOpen: (id: string) => void;
}

// One linked ticket inside a card: its state mark, the mono key and the title; a tap opens it.
export const LinkedTicketRow = ({ ticket, first, onOpen }: LinkedTicketRowProps) => {
  const { state, label } = linkedTicketState(ticket);
  const mark = MARKS[state];
  const key = linkedTicketKey(ticket);
  return (
    <Pressable
      role="link"
      aria-label={`${key} ${ticket.title}, ${label}`}
      onPress={() => onOpen(ticket.id)}
      className={cn("min-h-12 flex-row items-start gap-3 px-4 py-3 active:bg-accent", !first && "border-t border-border")}
    >
      <Icon as={mark.icon} className={cn("mt-0.5 size-4", mark.color)} />
      <Text className="font-mono text-xs leading-5 text-muted-foreground">{key}</Text>
      <Text numberOfLines={2} className={cn("min-w-0 flex-1 text-body", ticket.done && "text-muted-foreground")}>
        {ticket.title}
      </Text>
    </Pressable>
  );
};
