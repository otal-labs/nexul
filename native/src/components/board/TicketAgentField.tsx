import { useRouter } from "expo-router";
import Bot from "lucide-react-native/icons/bot";
import { useCSSVariable } from "uniwind";

import { TicketFieldButton } from "@/components/board/TicketFieldButton";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

// The play acting on the ticket.
export const TicketAgentField = ({ ticket, agent }: { ticket: Ticket; agent: string | undefined }) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  return (
    <TicketFieldButton
      ticket={ticket}
      permission="plays:run"
      verb="assign a ticket to an agent"
      name="Change agent"
      reads={`Agent, ${agent ?? "None"}`}
      className="shrink"
      onPress={() => router.push({ pathname: "/board/agent-picker", params: { ticketId: ticket.id } })}
    >
      <Bot size={16} color={String(muted)} />
      <Text numberOfLines={1} className={cn("shrink text-sm", !agent && "text-muted-foreground")}>
        {agent ?? "None"}
      </Text>
    </TicketFieldButton>
  );
};
