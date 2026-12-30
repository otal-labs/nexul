import { useCallback } from "react";
import { View } from "react-native";

import { BoardCycleLine } from "@/components/board/BoardCycleLine";
import { BoardFeed } from "@/components/board/BoardFeed";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { ScreenFill } from "@/components/screen/Screen";
import { Segments } from "@/components/Segments";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { SquareKanban } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useUpdateTicketStatus } from "@/hooks/TicketChangeHooks";
import { useFetchBoardTickets } from "@/hooks/TicketHooks";
import { useFetchProjectTicketTypes } from "@/hooks/TicketTypeHooks";
import { useBoardLook } from "@/hooks/useBoardLook";
import type { Project } from "@/models/Project";
import { useBoardStore, type BoardLook } from "@/stores/boardStore";

const EMPTY: Record<BoardLook, { title: string; message?: string }> = {
  all: { title: "No tickets yet", message: "One filed on the web or from a chat message shows here." },
  mine: { title: "Nothing here is yours" },
  cycle: { title: "No tickets in the running cycle" },
  view: { title: "No tickets match this view" },
};

// One project's board, the way the viewer last looked at it.
export const BoardSection = ({ project }: { project: Project }) => {
  const { data: statuses, error: statusesError } = useFetchProjectStatuses(project.id);
  const { tickets, doneIn, error: ticketsError } = useFetchBoardTickets(project.id);
  const { data: ticketTypes } = useFetchProjectTicketTypes(project.id);
  const { look, segments, tickets: kept, cycle, deleted } = useBoardLook({ projectId: project.id, tickets, statuses, ticketTypes });
  const setLook = useBoardStore((s) => s.setLook);
  const openView = useBoardStore((s) => s.openView);
  // mutate is stable, unlike the mutation's result object, so the drag context keeps its identity across renders.
  const { mutate: updateStatus, error: updateError } = useUpdateTicketStatus();
  const move = useCallback((id: string, status: string) => updateStatus({ id, status }), [updateStatus]);
  const error = statusesError ?? ticketsError;
  const loaded = !!statuses && !!tickets;
  const isPending = !error && !loaded;
  const waited = useLoaderShown(isPending);
  const nothing = doneIn && kept?.length === 0;

  return (
    <>
      {isPending && (
        <ScreenFill>
          <Skeleton message="Loading the board" />
        </ScreenFill>
      )}
      {error && !loaded && (
        <ScreenFill>
          <ErrorDisplay error={error} />
        </ScreenFill>
      )}
      {statuses && tickets && (
        <HandOff after={waited}>
          <BoardFeed
            project={project}
            statuses={kept && !nothing ? statuses : []}
            tickets={kept ?? []}
            ticketTypes={ticketTypes}
            doneIn={doneIn}
            onMove={move}
            header={
              <View>
                {error && <ErrorDisplay error={error} />}
                {updateError && <ErrorDisplay error={updateError} />}
                <Segments label="Which tickets" value={look} onChange={(next) => setLook(project.id, next)} segments={segments} />
                {cycle && <BoardCycleLine cycle={cycle} statuses={statuses} tickets={tickets} doneIn={doneIn} />}
                {deleted && (
                  <EmptyState
                    size="compact"
                    icon={SquareKanban}
                    title={`Deleted ${deleted}`}
                    message={`This view shows only tickets of a ${deleted} that no longer exists. Change the view on the web.`}
                    action={
                      <Button variant="outline" size="sm" onPress={() => openView(project.id, null)}>
                        <Text>Show all tickets</Text>
                      </Button>
                    }
                  />
                )}
                {nothing && !deleted && <EmptyState size="compact" icon={SquareKanban} {...EMPTY[look]} />}
                {!kept && <Skeleton message="Loading this view" />}
              </View>
            }
          />
        </HandOff>
      )}
    </>
  );
};
