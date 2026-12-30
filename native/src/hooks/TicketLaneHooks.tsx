import { useQuery } from "@tanstack/react-query";

import type { Lane, LanePage } from "@nexul/client-core/ticketLane";

import { api } from "@/api/client";
import { runStateChanged } from "@/hooks/TrailHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import type { LaneTicket } from "@/models/TicketLane";

export const getLaneKey = "getLane";

// The frames that move a ticket between the viewer's lanes, as the web follows them; the phone reads one workspace.
const laneQuery = defineQuery({
  key: getLaneKey,
  fetch: (workspaceId: string, lane: Lane, limit: number) =>
    api.get<LanePage<LaneTicket>>(`/api/tickets/lanes?workspace_id=${encodeURIComponent(workspaceId)}&lane=${lane}&limit=${limit}`),
  refreshes: {
    "ticket.created": "all",
    "ticket.status_changed": "all",
    "ticket.developer_changed": "all",
    "ticket.tester_changed": "all",
    "ticket.claimed": "all",
    "ticket.claim_released": "all",
    "ticket.claim_expired": "all",
    "ticket.project_changed": "all",
    "ticket.deleted": "all",
    // A merge closes the duplicate, and an unmerge opens it again, with no status frame of its own.
    "ticket.merged": "all",
    "ticket.unmerged": "all",
    // A lane reads the stage of a ticket's column, which moves with the column's own.
    "status.updated": {
      patch: (client, p) => {
        if (p.previous_kind !== p.status.kind) void client.invalidateQueries({ queryKey: [getLaneKey] });
      },
    },
    "status.deleted": "all",
    // A CI report only shows on the ticket (ADR 0280): it moves no lane.
    "ticket.evidence_changed": {
      patch: (client, p) => {
        if (p.cause !== "report") void client.invalidateQueries({ queryKey: [getLaneKey] });
      },
    },
    "play.run": {
      patch: (client, frame) => {
        if (frame.target_type === "ticket" && runStateChanged(frame)) void client.invalidateQueries({ queryKey: [getLaneKey] });
      },
    },
  },
  untilPushed: true,
});

// One request reads a window of one lane and every lane's count; a longer window keeps the rows shown while the rest load, and another lane keeps the counts alone.
export const useFetchLane = (lane: Lane, limit: number) => {
  const workspaceId = useCurrentWorkspaceId() ?? "";
  return useQuery({
    ...laneQuery.options(workspaceId, lane, limit),
    enabled: workspaceId !== "",
    placeholderData: (page, query) => {
      if (!page || query?.queryKey[1] !== workspaceId) return undefined;
      return query.queryKey[2] === lane ? page : { ...page, items: [], total: page.counts[lane] };
    },
  });
};
