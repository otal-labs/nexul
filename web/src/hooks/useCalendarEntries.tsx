import { useMemo } from "react";

import { dayKey, occurrencesByDay, viewDays, viewRange, type Meeting, type Occurrence } from "@nexul/client-core/calendar";
import type { OnCallShift } from "@nexul/client-core/onCall";

import { useFetchCalendarRange, useFetchDueTickets } from "@/hooks/CalendarHooks";
import { useFetchOnCallShifts } from "@/hooks/OnCallHooks";
import { useCalendarStore } from "@/stores/calendarStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import type { Ticket } from "@/models/Ticket";

// One time a meeting takes place, with the meeting it belongs to.
export interface MeetingEntry {
  occurrence: Occurrence;
  meeting: Meeting;
}

export interface DayEntries {
  due: Ticket[];
  meetings: MeetingEntry[];
  // The on-call weeks that start on the day; one already running when the view starts sits on its first day.
  onCall?: OnCallShift[] | undefined;
}

const noEntries: DayEntries = { due: [], meetings: [] };

export const entriesOn = (byDay: Map<string, DayEntries>, day: Date): DayEntries => byDay.get(dayKey(day)) ?? noEntries;

export interface ShownEntries extends DayEntries {
  hiddenDue: number;
  hiddenMeetings: number;
}

// Due tickets lead but leave a busy day two lines of meetings at least; a band with room to spare gives it to the other.
export const shownIn = (entries: DayEntries, room: number): ShownEntries => {
  const lines = entries.onCall ? room - 1 : room;
  const dueRoom = Math.max(Math.min(2, lines - 2), lines - entries.meetings.length);
  const due = entries.due.slice(0, dueRoom);
  const meetings = entries.meetings.slice(0, lines - due.length);
  return { onCall: entries.onCall, due, meetings, hiddenDue: entries.due.length - due.length, hiddenMeetings: entries.meetings.length - meetings.length };
};

// What the view shows; its days come from the view alone, so the grid stands while its entries load.
export const useCalendarEntries = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const view = useCalendarStore((s) => s.view);
  const anchor = useCalendarStore((s) => s.anchor);
  const days = useMemo(() => viewDays(view, anchor), [view, anchor]);
  const { from, to } = useMemo(() => viewRange(view, anchor), [view, anchor]);
  const first = dayKey(days[0] ?? anchor);
  const last = dayKey(days[days.length - 1] ?? anchor);
  const range = useFetchCalendarRange(workspaceId, from.toISOString(), to.toISOString());
  const due = useFetchDueTickets(workspaceId, first, last);
  const onCall = useFetchOnCallShifts(workspaceId, from.toISOString(), to.toISOString());

  const byDay = useMemo(() => {
    const meetings = new Map((range.data?.meetings ?? []).map((m) => [m.id, m]));
    const out = new Map<string, DayEntries>();
    for (const [key, occurrences] of occurrencesByDay(range.data?.occurrences ?? [])) {
      const entries = occurrences.flatMap((occurrence) => {
        const meeting = meetings.get(occurrence.meeting_id);
        return meeting ? [{ occurrence, meeting }] : [];
      });
      out.set(key, { due: [], meetings: entries });
    }
    for (const ticket of due.data ?? []) {
      const day = out.get(ticket.due_on) ?? { due: [], meetings: [] };
      out.set(ticket.due_on, { ...day, due: [...day.due, ticket] });
    }
    for (const shift of onCall.data ?? []) {
      const key = dayKey(new Date(Math.max(Date.parse(shift.starts_at), from.getTime())));
      const day = out.get(key) ?? { due: [], meetings: [] };
      out.set(key, { ...day, onCall: [...(day.onCall ?? []), shift] });
    }
    return out;
  }, [range.data, due.data, onCall.data, from]);

  const error = range.error ?? due.error ?? onCall.error;
  // Settled with nothing in it: the toolbar says so, since 42 blank cells alone read as still loading.
  const empty = !range.isPending && !due.isPending && !onCall.isFetching && !error && byDay.size === 0;
  return { view, days, byDay, error, empty };
};
