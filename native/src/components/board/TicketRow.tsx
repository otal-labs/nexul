import { memo, useContext } from "react";
import { Pressable, View } from "react-native";

import type { Person } from "@nexul/client-core/person";
import { claimTitle } from "@nexul/client-core/ticketClaim";
import { subProgressLabel, type SubProgress } from "@nexul/client-core/ticketLinks";
import { priorityLabel, ticketPriority } from "@nexul/client-core/ticketPriority";
import type { StatusKind } from "@nexul/client-core/boardStage";

import { BoardDragContext, useLifted, type Measurable } from "@/components/board/boardDrag";
import { isMarkedPriority, PriorityMark } from "@/components/board/PriorityIcon";
import { ClaimMark } from "@/components/board/TicketClaim";
import { Orbit } from "@/components/Orbit";
import { PersonAvatar } from "@/components/PersonAvatar";
import { StatusGlyph } from "@/components/StatusGlyph";
import { CircleDashed, ShieldCheck } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { titleLines } from "@/lib/titleLines";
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
const ROW = `${ticketRowClass} active:bg-accent`;
const NO_MOVES: { name: string; label: string }[] = [];
const HELD = `${ticketRowClass} opacity-35`;

// One line: the stage, the title, and at the right only what changes what you would do next.
export const TicketRowBody = ({ ticket, stage, person, proven, agent }: TicketRowBodyProps) => (
  <>
    <StatusGlyph kind={stage} size={20} />
    <Text numberOfLines={titleLines()} className="min-w-0 flex-1 text-body font-medium pr-0.5 tracking-[-0.2px]">
      {ticket.title}
    </Text>
    {agent && <Orbit size={18} live />}
    <PriorityMark priority={ticketPriority(ticket)} />
    <ClaimMark claim={ticket.claim} />
    {proven && <Icon as={ShieldCheck} className="size-[18px] text-success" />}
    {person && <PersonAvatar person={person} size={24} />}
    {!person && (
      <View className="size-6 items-center justify-center">
        <Icon as={CircleDashed} className="size-5 text-faint" />
      </View>
    )}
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
  const lifted = useLifted(drag, (held) => held?.ticket.id === ticket.id);
  return (
    <Pressable
      role="button"
      aria-label={rowLabel(row)}
      accessibilityHint={drag ? "Hold to move it to another status" : undefined}
      accessibilityActions={drag?.movesFrom[ticket.status] ?? NO_MOVES}
      onAccessibilityAction={({ nativeEvent }) => drag?.move(ticket.id, nativeEvent.actionName)}
      onPressIn={(e) => drag?.touch(ticket, e.currentTarget as unknown as Measurable)}
      onPress={() => onOpen(ticket.id)}
      className={lifted ? HELD : ROW}
    >
      <TicketRowBody ticket={ticket} stage={stage} person={person} proven={proven} agent={agent} />
    </Pressable>
  );
};

export const TicketRow = memo(TicketRowView);
