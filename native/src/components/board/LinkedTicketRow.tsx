import type { ReactNode } from "react";
import { View } from "react-native";

import { StatusKind } from "@nexul/client-core/boardStage";
import { linkedTicketKey, linkedTicketState, type LinkedTicket } from "@nexul/client-core/ticketLinks";

import { Row } from "@/components/Row";
import { StatusGlyph } from "@/components/StatusGlyph";
import { GitMerge } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";

interface LinkedTicketRowProps {
  ticket: LinkedTicket;
  // Its column's stage, where the viewer holds that project's columns.
  stage?: StatusKind | undefined;
  // Shown where the ticket is met by its key: a merge names one.
  showKey?: boolean;
  onOpen: (id: string) => void;
  // A control beside the row, such as Un-merge; the row itself still opens the ticket.
  action?: ReactNode;
}

// One linked ticket inside a well: its stage and its title; a tap opens it. A pull request that merged first shows as merged.
export const LinkedTicketRow = ({ ticket, stage, showKey = false, onOpen, action }: LinkedTicketRowProps) => {
  const { state, label } = linkedTicketState(ticket);
  const key = linkedTicketKey(ticket);
  return (
    <View className="flex-row flex-wrap items-center">
      <Row
        inset
        role="link"
        aria-label={`${key} ${ticket.title}, ${label}`}
        className="min-w-56 flex-1"
        leading={
          <>
            {state === "merged" && <Icon as={GitMerge} className="size-[18px] text-merged" />}
            {state !== "merged" && <StatusGlyph kind={ticket.done ? StatusKind.Done : (stage ?? StatusKind.Backlog)} />}
          </>
        }
        title={ticket.title}
        sub={showKey ? key : undefined}
        quiet={ticket.done}
        onPress={() => onOpen(ticket.id)}
      />
      {/* At large text the action wraps under the title instead of squeezing it to a word. */}
      {action && <View className="ml-auto pr-3">{action}</View>}
    </View>
  );
};
