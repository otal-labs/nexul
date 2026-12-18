import { useSortable } from "@dnd-kit/sortable";
import { useQueryClient } from "@tanstack/react-query";
import { MessageSquare, ShieldCheck } from "lucide-react";
import { memo, useState } from "react";
import { useNavigate } from "react-router";

import { findTicketPerson } from "@nexul/client-core/ticketPeople";

import type { DropTargetData } from "@/components/board/dragMove";
import { CardPerson } from "@/components/board/CardPerson";
import { CardRunMarks } from "@/components/board/CardRunMarks";
import { ClaimMark } from "@/components/board/ClaimMark";
import { PriorityMark } from "@/components/board/PriorityIcon";
import { TicketCardMenu } from "@/components/board/TicketCardMenu";
import { animateNearSlot } from "@/components/board/dragPreview";
import { TicketBlockedLine } from "@/components/board/TicketBlockedLine";
import { TicketSubProgress } from "@/components/board/TicketSubProgress";
import { hasColor, hueStyle, labelPillColor, ticketTypeColor } from "@/components/board/ticketTypeColor";
import { ticketTypeIcon } from "@/components/board/ticketTypeIcon";
import { NoFillBadge } from "@/components/ui/badge";
import { OverflowCount } from "@/components/OverflowCount";
import { useBoardCardData, useCanMoveTickets } from "@/hooks/useBoardCardData";
import { getProjectKey } from "@/hooks/ProjectHooks";
import { ticketIdByKeyQuery, ticketQuery } from "@/hooks/TicketHooks";
import { useFittingChildren } from "@/hooks/useFittingChildren";
import { useHoverPrefetch } from "@/hooks/useHoverPrefetch";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import type { Project } from "@/models/Project";
import { cardPerson, ticketPath, type Ticket } from "@/models/Ticket";
import { ticketPriority } from "@nexul/client-core/ticketPriority";
import { isBugType } from "@/models/TicketType";
import { useWorkspaceStore } from "@/stores/workspaceStore";

interface TicketCardProps {
  ticket: Ticket;
  collapsed?: boolean;
}

interface TicketCardBodyProps {
  ticket: Ticket;
  // The person on the eyebrow opens a picker; off on the drag overlay and for a viewer who can't write.
  assignable?: boolean;
}

// At most two labels show beside the type; the rest count as +N.
const CARD_LABELS = 2;

// Shared with TicketCardOverlay; memoized because dnd-kit re-renders every sortable on each pointer move.
export const TicketCardBody = memo(({ ticket, assignable = false }: TicketCardBodyProps) => {
  const { prefix, ticketTypes, labelColors, threadIndicators, provenTickets, statuses, people, subProgress } = useBoardCardData();
  const progress = subProgress?.[ticket.id];
  const person = cardPerson(ticket, statuses?.find((s) => s.id === ticket.status)?.kind);
  const shown = findTicketPerson(people, person);
  const hasThread = threadIndicators?.[ticket.id] === true;
  const ticketType = ticketTypes?.find((t) => t.id === ticket.type_id);
  const type = ticketType?.name ?? "";
  const labels = ticket.labels ?? [];
  const [labelsRef, fitting, labelSlack] = useFittingChildren<HTMLSpanElement>(Math.min(labels.length, CARD_LABELS));
  // Only an owner-set colour or a bug tints the icon, so an unset type never adds a second accent to the card.
  const typeIconColor = hasColor(ticketType?.color) || isBugType(type) ? ticketTypeColor(type, ticketType?.color) : "text-muted-foreground";

  const hiddenLabels = labels.slice(fitting);
  const labelRun = labels.length > 0 && (
    <>
      {/* Labels after the first drop out whole and are counted in +N, which lists them when opened; the first truncates when it alone is too long. */}
      <span ref={labelsRef} className="relative flex h-[18px] min-w-0 flex-wrap items-center gap-x-2 overflow-hidden">
        {labels.slice(0, CARD_LABELS).map((label, index) => (
          // A pill in the label's own hue; the type stays an icon, so the label is the card's one tinted shape.
          <span
            key={label}
            data-slot="label-chip"
            title={label}
            style={hueStyle(labelColors?.[label])}
            className={cn(
              "inline-flex h-[18px] min-w-0 items-center rounded-full px-1.5 font-medium",
              labelPillColor(label, labelColors?.[label]),
              index === 0 ? "shrink" : "shrink-0",
              index >= fitting && "invisible",
            )}
          >
            <span className="truncate">{label}</span>
          </span>
        ))}
      </span>
      {hiddenLabels.length > 0 && (
        // Its slot stays at the line's end so the fit never shifts; it is drawn right after the last label it extends (8px is the line's gap).
        <span className="flex shrink-0" style={{ transform: `translateX(-${labelSlack + (fitting === 0 ? 8 : 0)}px)` }}>
          <OverflowCount label={`${hiddenLabels.length} more ${hiddenLabels.length === 1 ? "label" : "labels"}`} items={hiddenLabels} />
        </span>
      )}
    </>
  );
  // Checks green, the newest test passed and the newest note, all on the current head (ADR 0225).
  const proven = provenTickets?.[ticket.id] === true && (
    <ShieldCheck className="size-3.5 shrink-0 text-success" role="img" aria-label="Proven: checks pass, tested and noted on the head">
      <title>Proven: checks pass, tested and noted on the head</title>
    </ShieldCheck>
  );
  const thread = hasThread && (
    <MessageSquare className="size-3.5 shrink-0 text-muted-foreground" role="img" aria-label="Has a thread">
      <title>Has a thread</title>
    </MessageSquare>
  );

  return (
    <>
      {/* The key leads like an eyebrow so the title gets the card's full width; who acts next closes the same line, leaving the labels a row of their own. */}
      <span className="relative flex min-h-4 flex-wrap items-center gap-x-1.5 pr-[22px] font-mono text-micro leading-4 text-muted-foreground">
        <span className="flex shrink-0 items-center gap-1.5">
          <span className="tabular-nums">{prefix}-{ticket.number}</span>
          {/* Beside the key, where the eye starts: urgent and high only, so most cards carry nothing new. */}
          <PriorityMark priority={ticketPriority(ticket)} />
        </span>
        {/* Whole or not at all: when a long key leaves no room the marks take a line of their own, so none is ever cut off. */}
        <span className="ml-auto flex h-4 shrink-0 items-center gap-x-1.5">
          <CardRunMarks ticketId={ticket.id} />
          <ClaimMark claim={ticket.claim} />
          {proven}
          {thread}
        </span>
        <span className="absolute top-0 right-0 flex h-4 items-center">
          <CardPerson ticket={ticket} person={person} shown={shown} assignable={assignable} />
        </span>
      </span>
      {/* Balanced, not pretty: pretty leaves a title like "…with open blockers" on a one-word last line. */}
      <span dir="auto" title={ticket.title} className="line-clamp-3 text-row font-book leading-snug break-words text-balance">{ticket.title}</span>
      <TicketBlockedLine ticketId={ticket.id} />
      {(type !== "" || labels.length > 0 || progress) && (
        <span className="flex min-w-0 items-center gap-2 overflow-hidden whitespace-nowrap text-micro leading-4 text-muted-foreground">
          {type !== "" && (
            // The type is its icon in its hue, named by the tooltip: the word beside it was a third kind of label on the row.
            <NoFillBadge icon={ticketTypeIcon(type)} color={typeIconColor} style={hueStyle(ticketType?.color)} title={type} className="shrink-0 [&>svg]:size-3.5">
              <span className="sr-only">{type}</span>
            </NoFillBadge>
          )}
          {progress && <TicketSubProgress progress={progress} />}
          {labelRun}
        </span>
      )}
    </>
  );
});

const TicketCardImpl = ({ ticket, collapsed = false }: TicketCardProps) => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const queryClient = useQueryClient();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  // Read at click time, not subscribed: cards re-render on every drag move and only the handlers need the prefix.
  const prefixOf = () => queryClient.getQueryData<Project>([getProjectKey, ticket.project_id])?.prefix;
  const open = () => navigate(wsPath(ticketPath(ticket, prefixOf())));
  // The same read the page makes for the path open() goes to.
  const prefetch = useHoverPrefetch((client) => {
    const prefix = prefixOf();
    if (prefix) return client.prefetchQuery(ticketIdByKeyQuery(`${prefix}-${ticket.number}`, workspaceId));
    return client.prefetchQuery(ticketQuery(ticket.id));
  });
  // A card moves by dragging it, so a viewer who can't write the ticket gets a card that only opens.
  const draggable = useCanMoveTickets();
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: ticket.id,
    disabled: { draggable: !draggable, droppable: collapsed },
    data: { type: "card", ticketId: ticket.id, statusId: ticket.status, categoryId: ticket.category_id } satisfies DropTargetData,
    transition: { duration: 200, easing: "ease" },
    animateLayoutChanges: animateNearSlot,
  });
  // The ghost remounts in every column it's dragged through; an entrance there reads as lag.
  const [mountedWhileDragging] = useState(isDragging);

  // dnd-kit's inline `transition` replaces the className's, so append; never opacity, or the drop's handover blinks.
  const dragTransition = transition
    ? `${transition}, border-color 150ms var(--ease-standard), translate 150ms var(--ease-standard)`
    : undefined;

  // Equivalent to dnd-kit's CSS.Transform.toString: translate3d plus per-axis scale while dragging.
  const dragCssTransform = transform
    ? `translate3d(${Math.round(transform.x)}px, ${Math.round(transform.y)}px, 0) scaleX(${transform.scaleX}) scaleY(${transform.scaleY})`
    : undefined;

  return (
    <TicketCardMenu ticket={ticket} disabled={isDragging} onOpen={open}>
      <div
        ref={setNodeRef}
        style={{ transform: dragCssTransform, transition: dragTransition }}
        data-no-enter={mountedWhileDragging || undefined}
        {...(draggable ? listeners : {})}
        {...attributes}
        {...prefetch}
        onClick={open}
        onKeyDown={(event) => {
          // Enter opens the ticket, matching native <button>; every other key goes to dnd-kit, whose pickup is Space.
          if (event.key === "Enter") {
            open();
            return;
          }
          if (draggable) listeners?.onKeyDown?.(event);
        }}
        className={cn(
          "group relative flex select-none flex-col gap-1.5 rounded-lg border border-border bg-card px-2.5 py-2 shadow-card transition-[border-color,translate] duration-150 ease-standard hover:border-muted-foreground/40 data-[state=open]:border-muted-foreground/40",
          draggable && "cursor-grab active:cursor-grabbing",
          !draggable && "cursor-pointer",
          // A 1px lift on hover; the before strip keeps the vacated pixel inside the card so the hover never flickers off.
          "before:absolute before:inset-x-0 before:-bottom-px before:h-px motion-safe:hover:-translate-y-px",
          "after:pointer-events-none after:absolute after:inset-0 after:rounded-[inherit] after:opacity-0 after:shadow-elevated after:transition-opacity after:duration-150 after:ease-standard hover:after:opacity-50",
          // TicketCardOverlay carries the "lifted" look; this is just a dimmed placeholder for the slot.
          isDragging && "opacity-40",
        )}
      >
        <span data-wash aria-hidden className="pointer-events-none absolute inset-0 rounded-[inherit] bg-success/15 opacity-0" />
        <TicketCardBody ticket={ticket} assignable={draggable} />
      </div>
    </TicketCardMenu>
  );
};

// Memoized so a ghost entering one column doesn't re-render every card on the board.
export const TicketCard = memo(TicketCardImpl);
