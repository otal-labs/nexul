import { useLocalSearchParams, useRouter } from "expo-router";

import { PRIORITIES, priorityKey, priorityLabel, ticketPriority, type TicketPriority } from "@nexul/client-core/ticketPriority";

import { PriorityIcon } from "@/components/board/PriorityIcon";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useSetTicketPriority } from "@/hooks/TicketChangeHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { ticketKey } from "@/models/Ticket";

// Five fixed levels, highest first; No priority clears it. A pick closes the sheet at once, and the ticket under it says why one was refused.
export const PriorityPickerScreen = () => {
  const router = useRouter();
  const { ticketId } = useLocalSearchParams<{ ticketId: string }>();
  const { data: ticket, error, isPending } = useFetchTicket(ticketId);
  const { data: project } = useFetchProject(ticket?.project_id);
  const setPriority = useSetTicketPriority();
  const current = ticket && ticketPriority(ticket);

  const pick = (priority: TicketPriority) => {
    if (priority !== current) setPriority.mutate({ id: ticketId, priority });
    router.back();
  };

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title={ticket ? `Priority · ${ticketKey(ticket, project?.prefix)}` : "Priority"} />
      {isPending && <Skeleton message="Loading the ticket" rows={5} />}
      {error && <ErrorDisplay error={error} />}
      {ticket &&
        PRIORITIES.map((priority) => (
          <PickerRow
            key={priorityKey(priority)}
            label={priorityLabel(priority)}
            selected={priority === current}
            onPress={() => pick(priority)}
            leading={<PriorityIcon priority={priority} />}
          />
        ))}
    </SheetBody>
  );
};
