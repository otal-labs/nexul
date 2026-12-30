import { useRouter } from "expo-router";
import { memo } from "react";

import { isCancelled, type Meeting, type Occurrence } from "@nexul/client-core/calendar";

import { AgendaRow } from "@/components/calendar/AgendaRow";
import { meetingQuery, useMeetingPlace } from "@/hooks/CalendarHooks";
import { timeRange } from "@/lib/meetingTime";
import { useReadAhead } from "@/lib/readAhead";

interface AgendaMeetingRowProps {
  meeting: Meeting;
  occurrence: Occurrence;
}

export const AgendaMeetingRow = memo(({ meeting, occurrence }: AgendaMeetingRowProps) => {
  const router = useRouter();
  const readAhead = useReadAhead();
  const place = useMeetingPlace(meeting);
  const cancelled = isCancelled(meeting);
  const open = () => {
    readAhead(meetingQuery.options(meeting.id));
    router.push(`/more/calendar/${meeting.id}?at=${encodeURIComponent(occurrence.starts_at)}`);
  };
  return (
    <AgendaRow
      time={timeRange(occurrence.starts_at, occurrence.ends_at)}
      title={meeting.title}
      sub={[cancelled && "Cancelled", place?.label].filter(Boolean).join(" · ")}
      off={cancelled}
      onPress={open}
    />
  );
});
AgendaMeetingRow.displayName = "AgendaMeetingRow";
