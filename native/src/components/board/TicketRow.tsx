import { memo, useContext } from "react";
import { Pressable } from "react-native";
import { GestureDetector } from "react-native-gesture-handler";
import Animated from "react-native-reanimated";

import type { Person } from "@nexul/client-core/person";
import { claimTitle } from "@nexul/client-core/ticketClaim";
import { subProgressLabel, type SubProgress } from "@nexul/client-core/ticketLinks";
import { priorityLabel, ticketPriority } from "@nexul/client-core/ticketPriority";
import type { StatusKind } from "@nexul/client-core/boardStage";

import { BoardDragContext, useCardDrag, useLifted } from "@/components/board/boardDrag";
import { isMarkedPriority, PriorityMark } from "@/components/board/PriorityIcon";
import { ClaimMark } from "@/components/board/TicketClaim";
import { Orbit } from "@/components/Orbit";
import { PersonAvatar } from "@/components/PersonAvatar";
import { StatusGlyph } from "@/components/StatusGlyph";
import { ShieldCheck } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";
import { ticketKey, type Ticket } from "@/models/Ticket";

export interface TicketRowBodyProps {
  ticket: Ticket;
  stage: StatusKind;
  // Whoever acts next: the tester while it is tested, else the developer.
  person?: Person | undefined;
  proven?: boolean | undefined;
  // The play running or queued on the ticket.
  agent?: string | undefined;
}

export const ticketRowClass = "min-h-12 flex-row items-center gap-3 px-5 py-2";

// One line: the stage, the title, and at the right only what changes what you would do next.
export const TicketRowBody = ({ ticket, stage, person, proven, agent }: TicketRowBodyProps) => (
  <>
    <StatusGlyph kind={stage} />
    <Text numberOfLines={1} className="min-w-0 flex-1 text-body font-medium tracking-[-0.2px]">
      {ticket.title}
    </Text>
    {agent && <Orbit size={18} live />}
    <PriorityMark priority={ticketPriority(ticket)} />
    <ClaimMark claim={ticket.claim} />
    {proven && <Icon as={ShieldCheck} className="size-[18px] text-success" />}
    {person && <PersonAvatar person={person} size={26} />}
  </>
);

const PROVEN_LABEL = "Proven: checks pass, tested and noted on the head";

interface TicketRowProps extends TicketRowBodyProps {
  projectPrefix: string | undefined;
  typeName: string | undefined;
  progress?: SubProgress | undefined;
  onOpen: (id: string) => void;
}

// The row reads as one control, so everything it stands for, seen or left to the ticket's own screen, is spoken in its name.
const rowLabel = ({ ticket, projectPrefix, typeName, progress, proven, agent }: Omit<TicketRowProps, "onOpen">) => {
  const priority = ticketPriority(ticket);
  const marks = [
    typeName,
    isMarkedPriority(priority) && `${priorityLabel(priority)} priority`,
    progress && subProgressLabel(progress),
    ticket.claim && claimTitle(ticket.claim),
    proven && PROVEN_LABEL,
    agent && `Agent ${agent}`,
    ...(ticket.labels ?? []),
  ].filter(Boolean);
  return [`${ticketKey(ticket, projectPrefix)} ${ticket.title}`, ...marks].join(", ");
};

// Tap opens the ticket; a long press picks the row up to drop on another status. The same moves are accessibility actions.
// Memoized: a frame that changes one ticket keeps the others' references, so only that row renders again.
const TicketRowView = ({ onOpen, ...row }: TicketRowProps) => {
  const { ticket, stage, person, proven, agent } = row;
  const drag = useContext(BoardDragContext);
  const { ref, gesture } = useCardDrag(ticket);
  const lifted = useLifted(drag, (held) => held?.ticket.id === ticket.id);
  const moves = (drag?.statuses ?? []).filter((s) => s.id !== ticket.status);
  const pressable = (
    <Animated.View ref={ref} collapsable={false} style={{ opacity: lifted ? 0.35 : 1 }}>
      <Pressable
        role="button"
        aria-label={rowLabel(row)}
        accessibilityHint={drag ? "Hold to move it to another status" : undefined}
        accessibilityActions={moves.map((s) => ({ name: s.id, label: `Move to ${s.name}` }))}
        onAccessibilityAction={({ nativeEvent }) => drag?.move(ticket.id, nativeEvent.actionName)}
        onPress={() => onOpen(ticket.id)}
        className={cn(ticketRowClass, "active:bg-accent")}
      >
        <TicketRowBody ticket={ticket} stage={stage} person={person} proven={proven} agent={agent} />
      </Pressable>
    </Animated.View>
  );
  return (
    <>
      {gesture && <GestureDetector gesture={gesture}>{pressable}</GestureDetector>}
      {!gesture && pressable}
    </>
  );
};

export const TicketRow = memo(TicketRowView);
