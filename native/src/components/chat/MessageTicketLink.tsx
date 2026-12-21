import { useRouter } from "expo-router";
import TicketIcon from "lucide-react-native/icons/ticket";
import { Pressable } from "react-native";

import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { cn } from "@/lib/utils";
import { ticketKey } from "@/models/Ticket";

// The ticket made from a message, by key and title; a viewer who may not read it sees nothing, so its title stays in its project.
export const MessageTicketLink = ({ ticketId, className }: { ticketId: string; className?: string }) => {
  const router = useRouter();
  const { data: ticket } = useFetchTicket(ticketId);
  const { data: project } = useFetchProject(ticket?.project_id);
  if (!ticket) return null;
  const key = ticketKey(ticket, project?.prefix);
  return (
    <Pressable
      role="link"
      aria-label={`Ticket ${key} ${ticket.title}`}
      onPress={() => router.push(`/board/ticket/${ticket.id}`, { withAnchor: true })}
      className={cn("min-h-11 max-w-full flex-row items-center gap-1.5 self-start rounded-md border border-input px-2.5 py-1.5 active:bg-accent", className)}
    >
      <Icon as={TicketIcon} className="size-3.5 text-muted-foreground" />
      <Text className="font-mono text-xs text-muted-foreground">{key}</Text>
      <Text numberOfLines={1} className="min-w-0 shrink text-xs text-muted-foreground">
        {ticket.title}
      </Text>
    </Pressable>
  );
};
