import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";

import type { CalendarFeed, CalendarRange, Meeting, Reply } from "@nexul/client-core/calendar";
import { conversationLabel } from "@nexul/client-core/chat";
import { httpUrl } from "@nexul/client-core/embed";
import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { useFetchConversations } from "@/hooks/ChatHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { defineQuery } from "@/lib/liveQuery";
import { recordQueries } from "@/lib/queryClient";
import { agendaWindow, dateOf } from "@/lib/agenda";
import { shownAtOnce } from "@/lib/shownAtOnce";
import type { Ticket } from "@/models/Ticket";
import { useToday } from "@/stores/clockStore";

export const getMeetingsKey = "getMeetings";
export const getMeetingKey = "getMeeting";
export const getDueTicketsKey = "getDueTickets";
export const getCalendarFeedKey = "getCalendarFeed";

// A call's link can hold the passcode that lets anyone in, so a kept meeting has none until the server answers.
const withoutLink = (meeting: Meeting): Meeting => ({ ...meeting, link: "" });

// A frame names the workspace, so only that workspace's agenda refetches; a reply covers every occurrence of the row.
const meetingsQuery = defineQuery({
  key: getMeetingsKey,
  fetch: (workspaceId: string | undefined, from: string, to: string) =>
    api.get<CalendarRange>(
      `/api/workspaces/${encodeURIComponent(workspaceId ?? "")}/meetings?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`,
    ),
  refreshes: {
    "meeting.created": { key: (p) => p.meeting.workspace_id },
    "meeting.updated": { key: (p) => p.meeting.workspace_id },
    "meeting.cancelled": { key: (p) => p.meeting.workspace_id },
    "meeting.restored": { key: (p) => p.meeting.workspace_id },
    "meeting.replied": { key: (p) => p.workspace_id },
  },
  kept: (range) => ({ ...range, meetings: range.meetings.map(withoutLink) }),
});

// Today and the 29 days after it, in the phone's own zone; the window is stable for the day, so it is one cache entry.
export const useAgendaWindow = () => {
  const today = useToday();
  return useMemo(() => agendaWindow(dateOf(today)), [today]);
};

export const useFetchMeetings = () => {
  const workspaceId = useCurrentWorkspaceId();
  const { from, to } = useAgendaWindow();
  return useQuery({ ...meetingsQuery.options(workspaceId, from, to), enabled: !!workspaceId });
};

export const meetingQuery = defineQuery({
  key: getMeetingKey,
  fetch: (id: string | undefined) => api.get<Meeting>(`/api/meetings/${encodeURIComponent(id ?? "")}`),
  refreshes: {
    "meeting.updated": { record: (p) => p.meeting.id },
    "meeting.cancelled": { record: (p) => p.meeting.id },
    "meeting.restored": { record: (p) => p.meeting.id },
    "meeting.replied": { record: (p) => p.meeting_id },
    // Notes on an occurrence of a series make it a meeting of its own, so a screen still open on the series refetches too.
    "meeting.call_notes_saved": {
      patch: (client, p) => {
        for (const id of [p.meeting.id, p.meeting.series_id]) {
          if (id) void client.invalidateQueries(recordQueries(getMeetingKey, id));
        }
      },
    },
  },
  kept: withoutLink,
});

export const useFetchMeeting = (id: string | undefined) => useQuery({ ...meetingQuery.options(id), enabled: !!id });

// The tickets due in the window, not in a project's list: it answers for the viewer across the whole workspace.
// A ticket frame carries no workspace, so every cached window refetches; only the open agenda is mounted to do it.
const dueTicketsQuery = defineQuery({
  key: getDueTicketsKey,
  fetch: (workspaceId: string | undefined, from: string, to: string) =>
    api.get<{ items: Ticket[] }>(
      `/api/tickets/due?workspace_id=${encodeURIComponent(workspaceId ?? "")}&from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`,
    ),
  refreshes: {
    "ticket.created": "all",
    "ticket.updated": "all",
    "ticket.status_changed": "all",
    "ticket.developer_changed": "all",
    "ticket.tester_changed": "all",
    "ticket.due_date_changed": "all",
    "ticket.finished": "all",
    "ticket.deleted": "all",
    "ticket.project_changed": "all",
  },
});

export const useFetchDueTickets = () => {
  const workspaceId = useCurrentWorkspaceId();
  const { fromDay, toDay } = useAgendaWindow();
  return useQuery({ ...dueTicketsQuery.options(workspaceId, fromDay, toDay), enabled: !!workspaceId });
};

const withReply = (meeting: Meeting, userId: string, reply: Reply): Meeting => ({
  ...meeting,
  invitees: meeting.invitees.map((invitee) => (invitee.user_id === userId ? { ...invitee, reply } : invitee)),
});

// The reply shows on the tap and goes back if it is refused; the answer is the whole meeting, so the open screen takes it.
export const useReplyToMeeting = (meetingId: string, userId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (reply: Exclude<Reply, "pending">) => api.put<Meeting>(`/api/meetings/${meetingId}/reply`, { reply })),
    ...shownAtOnce(client, [getMeetingKey, meetingId], (meeting: Meeting, reply: Exclude<Reply, "pending">) => withReply(meeting, userId, reply)),
    onSuccess: (meeting) => client.setQueryData([getMeetingKey, meeting.id], meeting),
  });
};

export interface CallNotesChange {
  call_notes: string;
  // The started occurrence of a repeating meeting the notes go on.
  slot?: string;
  // When the notes the editor opened with were saved; absent when there were none, so a save never lands over newer ones.
  call_notes_at?: string;
}

// A save refused because someone saved after the editor opened carries the meeting as it is now.
export const callNotesConflict = (error: unknown): Meeting | undefined => {
  if (!(error instanceof ApiError) || error.status !== 409) return undefined;
  const details = (error.body as { details?: Meeting } | null)?.details;
  return details?.id ? details : undefined;
};

// Any invitee writes them; on an occurrence of a series the server answers with that occurrence as a meeting of its own.
export const useSaveCallNotes = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", ({ id, change }: { id: string; change: CallNotesChange }) =>
      api.put<Meeting>(`/api/meetings/${encodeURIComponent(id)}/call-notes`, change)),
    onSuccess: (meeting) => client.setQueryData([getMeetingKey, meeting.id], meeting),
  });
};

export interface MeetingPlace {
  label: string;
  // Set when the place is a web link, which opens in the browser; a voice channel has no call screen on the phone.
  url?: string;
}

// The voice channel by name, else the link's host; undefined when it has neither. The channel list is only read for a voice meeting.
export const useMeetingPlace = (meeting: Meeting): MeetingPlace | undefined => {
  const { data: conversations } = useFetchConversations(meeting.voice_channel_id ? meeting.workspace_id : undefined);
  if (meeting.voice_channel_id) {
    const channel = conversations?.find((c) => c.id === meeting.voice_channel_id);
    if (conversations && !channel) return { label: "A voice channel you can't see" };
    return { label: channel ? conversationLabel(channel) : "Voice channel" };
  }
  const url = httpUrl(meeting.link);
  const host = url && /^https?:\/\/([^/?#]+)/i.exec(url)?.[1];
  if (url && host) return { label: host, url };
  return meeting.link ? { label: meeting.link } : undefined;
};

// The feed is the person's own; its frame reaches only their devices, so a reset elsewhere refetches it here.
const calendarFeedQuery = defineQuery({
  key: getCalendarFeedKey,
  fetch: () => api.get<CalendarFeed>("/api/calendar-feed"),
  refreshes: { "calendar.feed_changed": "all" },
  kept: false,
});

export const useFetchCalendarFeed = () => useQuery(calendarFeedQuery.options());

// Makes the feed's address, or resets it so the old one stops answering; the answer is the only time it is shown.
export const useMakeCalendarFeed = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", () => api.put<CalendarFeed>("/api/calendar-feed")),
    // The cache keeps the status only, so the address goes when the sheet does.
    onSuccess: (feed) => client.setQueryData<CalendarFeed>([getCalendarFeedKey], { on: feed.on, ...(feed.created_at && { created_at: feed.created_at }) }),
  });
};

export const useDeleteCalendarFeed = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", () => api.delete<null>("/api/calendar-feed")),
    onSuccess: () => client.setQueryData<CalendarFeed>([getCalendarFeedKey], { on: false }),
  });
};
