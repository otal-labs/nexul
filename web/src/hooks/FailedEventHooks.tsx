import { useInfiniteQuery } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { followEach, type LiveFollower } from "@/lib/live";
import type { FailedEventPage } from "@/models/FailedEvent";

const getFailedEventsKey = "getFailedEvents";

const PAGE = 20;

export const useFetchFailedEvents = () =>
  useInfiniteQuery({
    queryKey: [getFailedEventsKey],
    queryFn: async ({ pageParam }) => (await api.get<FailedEventPage>("/api/instance/failed-events", { params: { offset: pageParam, limit: PAGE } })).data,
    initialPageParam: 0,
    getNextPageParam: (last, pages) => (pages.length * PAGE < last.total ? pages.length * PAGE : undefined),
  });

export const useReplayFailedEvent = () =>
  useChange({
    mutationFn: requires("instance:write", async (id: string) => api.post(`/api/instance/failed-events/${encodeURIComponent(id)}/replay`)),
    refresh: [[getFailedEventsKey]],
    done: "Sent again",
  });

// The ones named by id, or with through that one and all listed after it, so one that failed meanwhile stays.
export const useDeleteFailedEvents = () =>
  useChange({
    mutationFn: requires("instance:write", async (which: { ids: string[] } | { through: string }) => {
      const query = new URLSearchParams("ids" in which ? which.ids.map((id) => ["id", id]) : { through: which.through });
      return (await api.delete<{ deleted: number }>(`/api/instance/failed-events?${query}`)).data;
    }),
    refresh: [[getFailedEventsKey]],
    done: ({ deleted }) => (deleted === 1 ? "1 failed event deleted" : `${deleted} failed events deleted`),
  });

// An automation that skips an event adds it to the list.
export const failedEventFollower: LiveFollower = followEach(["instance.failed_events_changed", "automation.event_skipped"], (_: unknown, { client }) =>
  client.invalidateQueries({ queryKey: [getFailedEventsKey] }),
);
