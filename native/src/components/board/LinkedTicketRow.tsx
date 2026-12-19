import CircleCheck from "lucide-react-native/icons/circle-check";
import Circle from "lucide-react-native/icons/circle";
import GitMerge from "lucide-react-native/icons/git-merge";
import type { LucideIcon } from "lucide-react-native";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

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
  // A control beside the row, such as Un-merge; the row itself still opens the ticket.
  action?: ReactNode;
}

// One linked ticket inside a card: its state mark, the mono key and the title; a tap opens it.
export const LinkedTicketRow = ({ ticket, first, onOpen, action }: LinkedTicketRowProps) => {
  const { state, label } = linkedTicketState(ticket);
  const mark = MARKS[state];
  const key = linkedTicketKey(ticket);
  return (
    <View className={cn("flex-row flex-wrap items-center", !first && "border-t border-border")}>
      <Pressable
        role="link"
        aria-label={`${key} ${ticket.title}, ${label}`}
        onPress={() => onOpen(ticket.id)}
        className="min-h-12 min-w-56 flex-1 flex-row items-start gap-3 px-4 py-3 active:bg-accent"
      >
        <Icon as={mark.icon} className={cn("mt-0.5 size-4", mark.color)} />
        <Text className="font-mono text-xs leading-5 text-muted-foreground">{key}</Text>
        <Text numberOfLines={2} className={cn("min-w-0 flex-1 text-body", ticket.done && "text-muted-foreground")}>
          {ticket.title}
        </Text>
      </Pressable>
      {/* At large text the action wraps under the title instead of squeezing it to a word. */}
      {action && <View className="ml-auto px-3 py-2">{action}</View>}
    </View>
  );
};
