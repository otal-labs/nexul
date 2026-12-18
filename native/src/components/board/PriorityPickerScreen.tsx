import { useLocalSearchParams, useRouter } from "expo-router";

import { PRIORITIES, priorityKey, priorityLabel, ticketPriority, type TicketPriority } from "@nexul/client-core/ticketPriority";

import { PriorityIcon } from "@/components/board/PriorityIcon";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchTicket, useSetTicketPriority } from "@/hooks/TicketHooks";
import { ticketKey } from "@/models/Ticket";

// Five fixed levels, highest first, the web's picker; No priority clears it.
export const PriorityPickerScreen = () => {
  const router = useRouter();
  const { ticketId } = useLocalSearchParams<{ ticketId: string }>();
  const { data: ticket, error, isPending } = useFetchTicket(ticketId);
  const { data: project } = useFetchProject(ticket?.project_id);
  const setPriority = useSetTicketPriority();
  const current = ticket && ticketPriority(ticket);

  const pick = (priority: TicketPriority) => {
    if (priority === current) return router.back();
    setPriority.mutate({ id: ticketId, priority }, { onSuccess: () => router.back() });
  };

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title={ticket ? `Priority · ${ticketKey(ticket, project?.prefix)}` : "Priority"} />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {setPriority.error && <ErrorDisplay error={setPriority.error} />}
      {ticket &&
        PRIORITIES.map((priority) => (
          <PickerRow
            key={priorityKey(priority)}
            label={priorityLabel(priority)}
            selected={priority === current}
            disabled={setPriority.isPending}
            onPress={() => pick(priority)}
            leading={<PriorityIcon priority={priority} />}
          />
        ))}
    </SheetBody>
  );
};
