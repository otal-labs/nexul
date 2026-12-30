import { memo } from "react";

import { StatusKind } from "@nexul/client-core/boardStage";
import { pullRequestsPhrase, type ShippedTicket } from "@nexul/client-core/shipped";

import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { StatusGlyph } from "@/components/StatusGlyph";
import { Text } from "@/components/ui/text";

interface ShippedTicketRowProps {
  ticket: ShippedTicket;
  // Left out for someone who can't open tickets.
  onOpen: ((id: string) => void) | undefined;
}

// The done mark, the title and when it shipped, then the key and its pull requests.
export const ShippedTicketRow = memo(({ ticket, onOpen }: ShippedTicketRowProps) => (
  <Row
    leading={<StatusGlyph kind={StatusKind.Done} />}
    title={ticket.title}
    sub={[ticket.key || "Ticket", pullRequestsPhrase(ticket.pull_requests)].filter(Boolean).join(" · ")}
    trailing={
      <Text className="text-row tabular-nums text-muted-foreground">
        <RelativeTime iso={ticket.shipped_at} />
      </Text>
    }
    onPress={onOpen && (() => onOpen(ticket.id))}
  />
));
ShippedTicketRow.displayName = "ShippedTicketRow";
