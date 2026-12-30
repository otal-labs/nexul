import { useRouter } from "expo-router";
import { View } from "react-native";

import { claimTitle, claimValue } from "@nexul/client-core/ticketClaim";
import { ticketDeveloper, ticketTester, TicketRole } from "@nexul/client-core/ticketPeople";
import { priorityLabel, ticketPriority } from "@nexul/client-core/ticketPriority";
import { reporterLabel } from "@nexul/client-core/ticketReporter";

import { PriorityIcon } from "@/components/board/PriorityIcon";
import { ClaimMark } from "@/components/board/TicketClaim";
import { TicketFieldChip } from "@/components/board/TicketFieldChip";
import { TicketPersonChip } from "@/components/board/TicketPersonChip";
import { TicketStatusChip } from "@/components/board/TicketStatusChip";
import { labelDot, labelDotStyle } from "@/components/board/ticketTypeColor";
import { TicketTypeIcon } from "@/components/board/TicketTypeIcon";
import { Chip, ChipWell } from "@/components/Chip";
import { TicketReleaseChip } from "@/components/release/TicketReleaseChip";
import { Bot, FilePenLine } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { useLabelColors } from "@/hooks/LabelHooks";
import { usePersonNamer } from "@/hooks/PeopleHooks";
import { useFetchTicketAgents } from "@/hooks/PlayQueueHooks";
import { useFetchProjectTicketTypes } from "@/hooks/TicketTypeHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";

const LabelChip = ({ label, color }: { label: string; color: string | undefined }) => (
  <Chip leading={<View className={cn("ml-1 size-2 rounded-full", labelDot(label, color))} style={labelDotStyle(color)} />} label={label} aria-label={`Label, ${label}`} />
);

// Everything a ticket is besides its words. What can be set from here and isn't is a ghost chip; a type or a release it lacks isn't shown.
export const TicketChips = ({ ticket, status }: { ticket: Ticket; status: BoardStatus | undefined }) => {
  const router = useRouter();
  const priority = ticketPriority(ticket);
  const { data: ticketTypes } = useFetchProjectTicketTypes(ticket.project_id);
  const { data: agents } = useFetchTicketAgents(ticket.project_id);
  const nameOf = usePersonNamer(useCurrentWorkspaceId());
  const labels = ticket.labels ?? [];
  const { data: colors } = useLabelColors(ticket.project_id, labels);
  const type = ticketTypes?.find((t) => t.id === ticket.type_id);
  const agent = agents?.[ticket.id];
  const reporter = ticket.reporter ? reporterLabel(ticket.reporter, nameOf) : "";
  return (
    <ChipWell>
      <TicketStatusChip ticket={ticket} status={status} />
      <TicketFieldChip
        ticket={ticket}
        permission="tickets:write"
        verb="set a ticket's priority"
        name="Change priority"
        reads={`Priority, ${priorityLabel(priority)}`}
        label={priority === "" ? "Priority" : priorityLabel(priority)}
        leading={<PriorityIcon priority={priority} className="size-4" />}
        unset={priority === ""}
        onPress={() => router.push({ pathname: "/board/priority-picker", params: { ticketId: ticket.id } })}
      />
      <TicketPersonChip role={TicketRole.Developer} holder={ticketDeveloper(ticket)} />
      <TicketFieldChip
        ticket={ticket}
        permission="plays:run"
        verb="assign a ticket to an agent"
        name="Change agent"
        reads={`Agent, ${agent ?? "None"}`}
        label={agent ?? "Agent"}
        leading={<Icon as={Bot} className="size-4 text-muted-foreground" />}
        unset={!agent}
        onPress={() => router.push({ pathname: "/board/agent-picker", params: { ticketId: ticket.id } })}
      />
      <TicketPersonChip role={TicketRole.Tester} holder={ticketTester(ticket)} />
      {type && <Chip leading={<TicketTypeIcon name={type.name} color={type.color} />} label={type.name} aria-label={`Type, ${type.name}`} />}
      <TicketReleaseChip ticketId={ticket.id} />
      {ticket.claim && <Chip leading={<ClaimMark claim={ticket.claim} />} label={claimValue(ticket.claim)} aria-label={claimTitle(ticket.claim)} />}
      {reporter !== "" && <Chip leading={<Icon as={FilePenLine} className="size-4 text-muted-foreground" />} label={`Filed by ${reporter}`} aria-label={`Filed by ${reporter}`} />}
      {labels.map((label) => (
        <LabelChip key={label} label={label} color={colors?.[label]} />
      ))}
    </ChipWell>
  );
};
