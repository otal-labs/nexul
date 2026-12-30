import { Row } from "@/components/Row";
import { Ticket as TicketIcon } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Well } from "@/components/Well";
import { useOpenTicket } from "@/hooks/useOpenTicket";
import { cn } from "@/lib/utils";
import type { Message } from "@/models/Chat";

interface MessageTicketLinkProps {
  message: Pick<Message, "ticket_id" | "ticket_key" | "ticket_title">;
  className?: string;
}

const TicketRow = ({ id, ticketKey, title, className }: { id: string; ticketKey: string; title: string; className?: string | undefined }) => {
  const openTicket = useOpenTicket();
  return (
    <Well className={cn("mt-1 py-0", className)}>
      <Row
        inset
        chevron
        role="link"
        aria-label={`Ticket ${ticketKey} ${title}`}
        leading={<Icon as={TicketIcon} className="size-[18px] text-muted-foreground" />}
        title={title}
        sub={ticketKey}
        onPress={() => openTicket(id)}
      />
    </Well>
  );
};

// The ticket made from a message, as the thread's list names it: its stage would be one more read per message. A viewer who may not read it gets no name, and no link.
export const MessageTicketLink = ({ message, className }: MessageTicketLinkProps) => {
  const { ticket_id: id, ticket_title: title } = message;
  if (!id || !title) return null;
  return <TicketRow id={id} ticketKey={message.ticket_key || id} title={title} className={className} />;
};
