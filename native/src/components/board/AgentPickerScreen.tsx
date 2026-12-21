import { useLocalSearchParams, useRouter } from "expo-router";
import { ScrollView } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchTicketThreadPlays } from "@/hooks/PlayHooks";
import { useAssignPlay, useCancelQueuedRun, useFetchPlayQueue } from "@/hooks/PlayQueueHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { ticketKey } from "@/models/Ticket";

// The ticket plays the viewer may run here; a pick queues it on their own computer, No agent takes their waiting one back.
export const AgentPickerScreen = () => {
  const router = useRouter();
  const { ticketId } = useLocalSearchParams<{ ticketId: string }>();
  const { data: ticket, error, isPending } = useFetchTicket(ticketId);
  const { data: project } = useFetchProject(ticket?.project_id);
  const { data: plays, error: playsError } = useFetchTicketThreadPlays(ticket?.project_id);
  const { data: queue } = useFetchPlayQueue("ticket", ticketId);
  const { data: me } = useFetchMe(true);
  const assign = useAssignPlay();
  const cancel = useCancelQueuedRun();
  // Only the viewer's own waiting assignment is theirs to mark and take back; one started is the run's to stop.
  const mine = queue?.items.find((it) => it.status === "queued" && it.moment === "ticket.assigned" && it.person_id === me?.user.id);
  const busy = assign.isPending || cancel.isPending;

  const pick = (playId: string) => {
    if (playId === mine?.play_id) return router.back();
    assign.mutate({ playId, ticketId }, { onSuccess: () => router.back() });
  };

  const unassign = () => {
    if (!mine) return router.back();
    cancel.mutate(mine.id, { onSuccess: () => router.back() });
  };

  return (
    <SheetBody role="radiogroup">
      <SheetTitle title={ticket ? `Agent · ${ticketKey(ticket, project?.prefix)}` : "Agent"} />
      {(isPending || (ticket && !plays && !playsError)) && <LoadingDisplay />}
      {(error ?? playsError) && <ErrorDisplay error={error ?? playsError} />}
      {(assign.error ?? cancel.error) && <ErrorDisplay error={assign.error ?? cancel.error} />}
      {plays?.length === 0 && <Text className="px-5 pb-4 text-sm text-muted-foreground">No ticket play you may run in this project.</Text>}
      {plays && plays.length > 0 && (
        <>
          <Text className="px-5 pb-2 text-sm text-muted-foreground">Runs on your own computer.</Text>
          <ScrollView className="max-h-96">
            <PickerRow label="No agent" selected={!mine} disabled={busy} onPress={unassign} />
            {plays.map((play) => (
              <PickerRow key={play.id} label={play.label} selected={play.id === mine?.play_id} disabled={busy} onPress={() => pick(play.id)} />
            ))}
          </ScrollView>
        </>
      )}
    </SheetBody>
  );
};
