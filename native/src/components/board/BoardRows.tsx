import { memo } from "react";
import { Pressable, View } from "react-native";

import type { Person } from "@nexul/client-core/person";
import type { SubProgress, SubProgressByTicket } from "@nexul/client-core/ticketLinks";
import type { TicketPersonRef } from "@nexul/client-core/ticketPeople";
import { StatusKind } from "@nexul/client-core/boardStage";

import { ChevronRight } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import type { TicketType } from "@/hooks/TicketTypeHooks";
import type { BoardStatus } from "@/models/Status";
import { cardPerson, type Ticket } from "@/models/Ticket";

export type BoardRow =
  | { kind: "head"; key: string; status: BoardStatus; count: number | undefined; open: boolean; first: boolean }
  | {
      kind: "ticket";
      key: string;
      ticket: Ticket;
      stage: StatusKind;
      person: Person | undefined;
      typeName: string | undefined;
      progress: SubProgress | undefined;
      proven: boolean;
      agent: string | undefined;
    };

// A status the viewer never folded or opened starts folded when it is a done status, since finished work is counted, not read.
export const isFolded = (status: BoardStatus, folds: Record<string, boolean> | undefined) => folds?.[status.id] ?? status.kind === StatusKind.Done;

interface BoardRowsInput {
  statuses: BoardStatus[];
  tickets: Ticket[];
  ticketTypes: TicketType[] | undefined;
  folds: Record<string, boolean> | undefined;
  subProgress: SubProgressByTicket | undefined;
  proven: Record<string, boolean> | undefined;
  agents: Record<string, string> | undefined;
  personOf: (ref: TicketPersonRef) => Person;
  // False while the done tickets aren't here, when a done status is counted by doneCounts or not at all.
  doneIn: boolean;
  doneCounts: Record<string, number> | undefined;
}

// What is under way comes before what waits, so the first screen is the work and not the backlog.
const PLACE: Record<StatusKind, number> = {
  [StatusKind.Progress]: 0,
  [StatusKind.Review]: 1,
  [StatusKind.Testing]: 2,
  [StatusKind.Backlog]: 3,
  [StatusKind.Done]: 4,
};

// Each status is flattened to a head row, then its tickets in position order unless it is folded, so a list mounts only the rows in view.
export const buildBoardRows = ({ statuses, tickets, ticketTypes, folds, subProgress, proven, agents, personOf, doneIn, doneCounts }: BoardRowsInput): BoardRow[] => {
  const types = new Map(ticketTypes?.map((type) => [type.id, type.name]));
  const byStatus = new Map<string, Ticket[]>();
  for (const ticket of tickets) {
    const column = byStatus.get(ticket.status);
    if (column) column.push(ticket);
    if (!column) byStatus.set(ticket.status, [ticket]);
  }
  const inPlace = [...statuses].sort((a, b) => PLACE[a.kind] - PLACE[b.kind] || a.position - b.position);
  // A status with nothing in it says nothing while others have tickets; a picked-up row still finds it in the drop bar.
  const away = (status: BoardStatus) => status.kind === StatusKind.Done && !doneIn;
  const countOf = (status: BoardStatus) => {
    if (away(status)) return doneCounts && (doneCounts[status.id] ?? 0);
    return byStatus.get(status.id)?.length ?? 0;
  };
  const told = tickets.length === 0 ? inPlace : inPlace.filter((status) => byStatus.has(status.id) || (away(status) && countOf(status) !== 0));
  return told.flatMap((status, i): BoardRow[] => {
    const column = byStatus.get(status.id) ?? [];
    const open = !isFolded(status, folds);
    const head: BoardRow = { kind: "head", key: `head-${status.id}`, status, count: countOf(status), open, first: i === 0 };
    if (!open) return [head];
    return [
      head,
      ...column
        .sort((a, b) => a.position - b.position)
        .map((ticket): BoardRow => {
          const person = cardPerson(ticket, status.kind);
          return {
            kind: "ticket",
            key: ticket.id,
            ticket,
            stage: status.kind,
            person: person.login ? personOf(person) : undefined,
            typeName: types.get(ticket.type_id),
            progress: subProgress?.[ticket.id],
            proven: proven?.[ticket.id] === true,
            agent: agents?.[ticket.id],
          };
        }),
    ];
  });
};

interface StatusHeadRowProps {
  status: BoardStatus;
  // Undefined while its tickets are on their way.
  count: number | undefined;
  open: boolean;
  // Every section but the first is ruled off from the one above it.
  first: boolean;
  onToggle: (statusId: string, open: boolean) => void;
}

// A status's section head: its name and count; a tap folds or opens the tickets under it, and only a folded one shows a chevron.
const StatusHeadRowView = ({ status, count, open, first, onToggle }: StatusHeadRowProps) => (
  <View className={first ? "" : "pt-2"}>
    {!first && <View className="h-px bg-border" />}
    <Pressable
      role="button"
      aria-label={`${status.name}, ${count === undefined ? "tickets loading" : `${count} ${count === 1 ? "ticket" : "tickets"}`}`}
      aria-expanded={open}
      onPress={() => onToggle(status.id, open)}
      className="min-h-11 flex-row items-center gap-1.5 px-5 pt-1 active:bg-accent"
    >
      <Text numberOfLines={1} className="min-w-0 flex-1 text-label font-medium text-muted-foreground">
        {status.name}
      </Text>
      <Text className="text-label tabular-nums text-muted-foreground">{count ?? "–"}</Text>
      {!open && <Icon as={ChevronRight} className="-mr-1 size-4 text-faint" />}
    </Pressable>
  </View>
);

export const StatusHeadRow = memo(StatusHeadRowView);
