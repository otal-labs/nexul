import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { useCallback, useMemo, type ReactElement } from "react";
import { View, type ScrollViewProps } from "react-native";
import { GestureDetector, ScrollView } from "react-native-gesture-handler";

import { useHideBar } from "@/components/bar/useHideBar";
import { BoardDragContext, useBoardDragState, useBoardGesture, useLifted } from "@/components/board/boardDrag";
import { BoardDragLayer } from "@/components/board/BoardDragLayer";
import { buildBoardRows, StatusHeadRow, type BoardRow } from "@/components/board/BoardRows";
import { TicketRow } from "@/components/board/TicketRow";
import { useScreenList } from "@/components/screen/Screen";
import { useActionState } from "@/hooks/useActionState";
import { useTicketPersonLookup } from "@/hooks/PeopleHooks";
import { useFetchTicketAgents } from "@/hooks/PlayQueueHooks";
import { useFetchProvenTickets } from "@/hooks/TicketEvidenceHooks";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useFetchSubProgress } from "@/hooks/TicketLinkHooks";
import type { TicketType } from "@/hooks/TicketTypeHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { useReadAhead } from "@/lib/readAhead";
import type { Project } from "@/models/Project";
import type { BoardStatus } from "@/models/Status";
import type { Ticket } from "@/models/Ticket";
import { useBoardStore } from "@/stores/boardStore";

interface BoardFeedProps {
  project: Project;
  statuses: BoardStatus[];
  tickets: Ticket[];
  ticketTypes: TicketType[] | undefined;
  // False while the done tickets aren't here; doneCounts then says how many each column holds, once it is read.
  doneIn: boolean;
  doneCounts: Record<string, number> | undefined;
  header: ReactElement;
  onMove: (ticketId: string, statusId: string) => void;
}

// The rows' long-press drag only coexists with the scroll through gesture-handler's own scroll view.
const GestureScrollView = (props: ScrollViewProps) => <ScrollView {...props} />;

const rowKey = (row: BoardRow) => row.key;
const rowKind = (row: BoardRow) => row.kind;

// Every status's section in one list, and the layer a held row is dragged on over it.
export const BoardFeed = ({ project, statuses, tickets, ticketTypes, doneIn, doneCounts, header, onMove }: BoardFeedProps) => {
  const router = useRouter();
  const { progressViewOffset: _, ...list } = useScreenList();
  const personOf = useTicketPersonLookup(useCurrentWorkspaceId());
  const folds = useBoardStore((s) => s.folds[project.id]);
  const setFolded = useBoardStore((s) => s.setFolded);
  const { data: subProgress } = useFetchSubProgress(true);
  const { data: proven } = useFetchProvenTickets(project.id);
  const { data: agents } = useFetchTicketAgents(project.id);
  const rows = useMemo(
    () => buildBoardRows({ statuses, tickets, ticketTypes, folds, subProgress, proven, agents, personOf, doneIn, doneCounts }),
    [statuses, tickets, ticketTypes, folds, subProgress, proven, agents, personOf, doneIn, doneCounts],
  );
  const toggleSection = useCallback((statusId: string, open: boolean) => setFolded(project.id, statusId, open), [project.id, setFolded]);
  const readAhead = useReadAhead();
  const openTicket = useCallback(
    (id: string) => {
      readAhead(ticketQuery.options(id, ""));
      router.push(`/board/ticket/${id}`);
    },
    [router, readAhead],
  );
  const drag = useBoardDragState(statuses, onMove);
  const holding = useLifted(drag, (held) => !!held);
  // The drop targets take the bar's place.
  useHideBar(holding);
  // Without tickets:write a row can't be held or moved, so the drag context is simply absent.
  const canMove = useActionState({ permission: "tickets:write", projectId: project.id }).state === "live";
  const hold = useBoardGesture(drag);
  const gesture = useMemo(() => hold.enabled(canMove), [hold, canMove]);

  const renderItem = useCallback(
    ({ item }: { item: BoardRow }) => {
      if (item.kind === "head") return <StatusHeadRow status={item.status} count={item.count} open={item.open} first={item.first} onToggle={toggleSection} />;
      return (
        <TicketRow
          ticket={item.ticket}
          stage={item.stage}
          person={item.person}
          projectPrefix={project.prefix}
          typeName={item.typeName}
          progress={item.progress}
          proven={item.proven}
          agent={item.agent}
          onOpen={openTicket}
        />
      );
    },
    [project.prefix, toggleSection, openTicket],
  );

  return (
    <BoardDragContext value={canMove ? drag : null}>
      <GestureDetector gesture={gesture}>
        <View className="flex-1">
      <LegendList
        {...list}
        className="flex-1"
        data={rows}
        keyExtractor={rowKey}
        renderItem={renderItem}
        renderScrollComponent={GestureScrollView}
        estimatedItemSize={48}
        getItemType={rowKind}
        recycleItems
        scrollEnabled={!holding}
        ListHeaderComponent={header}
      />
        </View>
      </GestureDetector>
      <BoardDragLayer personOf={personOf} />
    </BoardDragContext>
  );
};
