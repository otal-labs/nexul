import { Pressable } from "react-native";

import { ticketDeveloper, TicketRole } from "@nexul/client-core/ticketPeople";

import { ActionButton } from "@/components/action/ActionButton";
import { FLOAT } from "@/components/ui/capsule";
import { MessageSquare } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useSetTicketPerson } from "@/hooks/TicketChangeHooks";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";

interface TicketFooterProps {
  ticket: Ticket;
  onOpenThread: () => void;
  opening: boolean;
}

// The two things a ticket is opened for: talking about it, and taking it while nobody holds it.
export const TicketFooter = ({ ticket, onOpenThread, opening }: TicketFooterProps) => {
  const { data: me } = useFetchMe(true);
  const setPerson = useSetTicketPerson();
  return (
    <>
      <Pressable
        role="button"
        aria-label="Message the thread"
        accessibilityHint="Opens the ticket's thread in Chat"
        disabled={opening}
        onPress={onOpenThread}
        className={cn("h-[58px] min-w-0 flex-1 flex-row items-center gap-2.5 rounded-full pl-4 pr-3 active:bg-float-selected", FLOAT)}
      >
        <Icon as={MessageSquare} className="size-5 text-muted-foreground" />
        <Text numberOfLines={1} className="min-w-0 flex-1 text-body text-muted-foreground">
          Message the thread
        </Text>
      </Pressable>
      {me && ticketDeveloper(ticket).key === "" && (
        <ActionButton
          permission="tickets:write"
          projectId={ticket.project_id}
          verb="assign tickets"
          name="Assign to me"
          variant="outline"
          className={cn("h-[58px] px-5 active:bg-float-selected", FLOAT)}
          onPress={() => setPerson.mutate({ id: ticket.id, role: TicketRole.Developer, login: me.user.login })}
        >
          <Text>Assign to me</Text>
        </ActionButton>
      )}
    </>
  );
};
