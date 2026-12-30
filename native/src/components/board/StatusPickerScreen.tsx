import { useLocalSearchParams, useRouter } from "expo-router";
import { ScrollView, useWindowDimensions } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { StatusGlyph } from "@/components/StatusGlyph";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useUpdateTicketStatus } from "@/hooks/TicketChangeHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { ticketKey } from "@/models/Ticket";

type StatusPickerParams = {
  ticketId: string;
  projectId: string;
  currentStatusId?: string;
};

// A pick closes the sheet at once; the ticket under it already shows the new status, or says why it was refused.
export const StatusPickerScreen = () => {
  const router = useRouter();
  const { height } = useWindowDimensions();
  const { ticketId, projectId, currentStatusId } = useLocalSearchParams<StatusPickerParams>();
  const { data: statuses, error, isPending } = useFetchProjectStatuses(projectId);
  const { data: ticket } = useFetchTicket(ticketId);
  const { data: project } = useFetchProject(projectId);
  const updateStatus = useUpdateTicketStatus();
  const current = ticket?.status ?? currentStatusId;

  const pick = (status: string) => {
    if (status !== current) updateStatus.mutate({ id: ticketId, status });
    router.back();
  };

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title={ticket ? `Status · ${ticketKey(ticket, project?.prefix)}` : "Status"} />
      {isPending && <Skeleton message="Loading statuses" rows={5} />}
      {error && !statuses && <ErrorDisplay error={error} />}
      {statuses && (
        <ScrollView style={{ maxHeight: height * 0.6 }}>
          {statuses.map((status) => (
            <PickerRow key={status.id} label={status.name} selected={status.id === current} onPress={() => pick(status.id)} leading={<StatusGlyph kind={status.kind} />} />
          ))}
        </ScrollView>
      )}
    </SheetBody>
  );
};
