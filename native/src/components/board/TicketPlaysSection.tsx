import { useRouter } from "expo-router";

import type { StatusKind } from "@nexul/client-core/boardStage";
import { isTrailActive } from "@nexul/client-core/trail";

import { TicketFold } from "@/components/board/TicketFold";
import { RunRow } from "@/components/plays/RunRow";
import { Row } from "@/components/Row";
import { CirclePlay, History } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Well } from "@/components/Well";
import { useFetchTargetRuns } from "@/hooks/TrailHooks";
import { useActionState } from "@/hooks/useActionState";
import { useOpenRun } from "@/hooks/useOpenRun";
import type { Ticket } from "@/models/Ticket";

// Starting a play, behind one row that reads the list only when it is opened, and the runs that ended.
export const TicketPlaysSection = ({ ticket, stage }: { ticket: Ticket; stage: StatusKind | undefined }) => {
  const router = useRouter();
  const openRun = useOpenRun("board");
  const { data: runs } = useFetchTargetRuns("ticket", ticket.id);
  const canRun = useActionState({ permission: "plays:run", projectId: ticket.project_id }).state === "live" && !!stage;
  const ended = runs?.filter((run) => !isTrailActive(run.state)) ?? [];
  if (!canRun && ended.length === 0) return null;
  return (
    <Well>
      {canRun && (
        <Row
          inset
          chevron
          leading={<Icon as={CirclePlay} className="size-5 text-soft-foreground" />}
          title="Run a play"
          onPress={() => router.push({ pathname: "/board/ticket-plays", params: { ticketId: ticket.id, projectId: ticket.project_id, stage } })}
        />
      )}
      {ended.length > 0 && (
        <TicketFold title="Earlier runs" count={ended.length} leading={<Icon as={History} className="size-5 text-soft-foreground" />}>
          {ended.map((run) => (
            <RunRow key={run.id} run={run} title={run.play_label} onOpen={openRun} />
          ))}
        </TicketFold>
      )}
    </Well>
  );
};
