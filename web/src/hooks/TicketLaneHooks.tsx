import { keepPreviousData, useQuery, type QueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { followEach, type LiveFollower } from "@/lib/live";
import type { Lane, LanePage } from "@nexul/client-core/ticketLane";

import type { LaneTicket } from "@/models/TicketLane";

const getLaneKey = "getLane";

// A lane is one project's, or every project's of a workspace.
type LanePlace = { projectId: string } | { workspaceId: string };

// One request reads a window of one lane and every lane's count, so the whole view is one request at any length.
export const useFetchLane = (place: LanePlace, lane: Lane | null, limit: number) =>
  useQuery({
    queryKey: [getLaneKey, place, lane, limit],
    queryFn: async () =>
      (
        await api.get<LanePage<LaneTicket>>("/api/tickets/lanes", {
          params: { ...("projectId" in place ? { project_id: place.projectId } : { workspace_id: place.workspaceId }), lane, limit },
        })
      ).data,
    enabled: !!lane && ("projectId" in place ? !!place.projectId : !!place.workspaceId),
    // A longer window keeps the rows already shown while the rest load.
    placeholderData: keepPreviousData,
  });

// Refetches only the lanes a frame's project reaches: that project's, and its workspace's (any, when the frame names none).
export const lanesMoved = (client: QueryClient, projectId: string, workspaceId?: string) =>
  client.invalidateQueries({
    queryKey: [getLaneKey],
    predicate: ({ queryKey }) => {
      const place = queryKey[1] as LanePlace;
      if ("projectId" in place) return place.projectId === projectId;
      return !workspaceId || place.workspaceId === workspaceId;
    },
  });

// Frames that move a ticket between the viewer's lanes; a run's state change arrives through trailFollower.
const movingTopics = [
  "ticket.created", "ticket.status_changed", "ticket.developer_changed", "ticket.tester_changed",
  "ticket.claimed", "ticket.claim_released", "ticket.claim_expired",
];

export const ticketLaneFollower: LiveFollower = {
  ...followEach(movingTopics, ({ ticket }: { ticket: { project_id: string } }, { client }) => lanesMoved(client, ticket.project_id)),
  // A CI report only shows on the ticket (ADR 0280): it moves no lane.
  "ticket.evidence_changed": ({ project_id: projectId, cause }: { project_id: string; cause: string }, { client }) =>
    cause !== "report" && lanesMoved(client, projectId),
  "ticket.project_changed": ({ project_id: projectId, previous_project_id: previous }: { project_id: string; previous_project_id: string }, { client }) =>
    Promise.all([lanesMoved(client, projectId), lanesMoved(client, previous)]),
  // Its project's lanes, not only a page showing it: a deleted eighth row still changes the count above five.
  "ticket.deleted": ({ project_id: projectId }: { project_id: string }, { client }) => lanesMoved(client, projectId),
};
