import { useQuery } from "@tanstack/react-query";

import { answerFor, type EntityExplanation } from "@nexul/client-core/actionState";
import type { VoiceOccupancy, VoiceOccupant } from "@nexul/client-core/voice";

import { api } from "@/api/client";
import { useFetchConversations } from "@/hooks/ChatHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";

export const getVoiceOccupancyKey = "getVoiceOccupancy";
export const getChannelExplanationKey = "getChannelExplanation";

// A frame carries the call's whole occupant list, so it replaces that one entry with no request.
const voiceOccupancyQuery = defineQuery({
  key: getVoiceOccupancyKey,
  fetch: () => api.get<VoiceOccupancy>("/api/voice/occupancy"),
  refreshes: {
    "voice.occupancy.changed": {
      patch: (client, p) =>
        client.setQueriesData<VoiceOccupancy>({ queryKey: [getVoiceOccupancyKey] }, (all) => all && { ...all, [p.conversation_id]: p.occupants }),
    },
  },
  untilPushed: true,
  kept: false,
});

const NOBODY: VoiceOccupant[] = [];

// Who is in the call held in this thread's own room (ADR 0289); empty while nobody is.
export const useHuddleOccupants = (conversationId: string): VoiceOccupant[] => {
  const { data } = useQuery({ ...voiceOccupancyQuery.options(), select: (all) => all[conversationId] });
  return data ?? NOBODY;
};

const channelExplanationQuery = defineQuery({
  key: getChannelExplanationKey,
  fetch: (channelId: string) => api.get<EntityExplanation>(`/api/permissions/explain?resource_type=channel&resource_id=${encodeURIComponent(channelId)}`),
  // A change to the viewer's own access already refetches every read, and only that one moves this answer.
  refreshes: {},
});

// Whoever may post in a thread may join its huddle; only a channel's rules can take posting away, as on the web.
export const useMayHuddle = (conversationId: string): boolean => {
  const { data: conversations } = useFetchConversations(useCurrentWorkspaceId());
  const channel = conversations?.find((c) => c.id === conversationId)?.kind === "channel";
  const { data } = useQuery({ ...channelExplanationQuery.options(conversationId), enabled: channel });
  return answerFor(data, "channels:post")?.allowed !== false;
};
