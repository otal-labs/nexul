import { isCancelled, occurrenceTimes } from "@nexul/client-core/calendar";

import { CallNotesSection } from "@/components/calendar/CallNotesSection";
import { MeetingActions } from "@/components/calendar/MeetingActions";
import { MeetingFacts } from "@/components/calendar/MeetingFacts";
import { MeetingNotes } from "@/components/calendar/MeetingNotes";
import { MeetingPeople } from "@/components/calendar/MeetingPeople";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { DialogBody, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchMeeting } from "@/hooks/CalendarHooks";
import { formatLongDay, formatTimeRange } from "@/utils/CalendarUtility";
import { isMissing } from "@/utils/isMissing";

interface MeetingPanelProps {
  meetingId: string;
  slot: string;
}

// The open meeting: its title and time, then where, the people, the notes and the call notes, with what the viewer can do at the foot.
export const MeetingPanel = ({ meetingId, slot }: MeetingPanelProps) => {
  const { data, error, isPending } = useFetchMeeting(meetingId);
  // A meeting deleted or closed to this person while it is open leaves only the word that it is gone.
  const gone = isMissing(error);
  const meeting = gone ? undefined : data;
  const times = meeting && occurrenceTimes(meeting, slot);
  return (
    <>
      <DialogHeader>
        <DialogTitle className={meeting && isCancelled(meeting) ? "text-muted-foreground line-through" : undefined}>{meeting?.title ?? (gone ? "This meeting isn't on your calendar" : "Meeting")}</DialogTitle>
        <DialogDescription>
          {times && `${formatLongDay(times.starts_at)}, ${formatTimeRange(times.starts_at, times.ends_at)}`}
          {gone && "Its organiser took you off the list, or it was deleted."}
          {!times && !gone && "Loading…"}
        </DialogDescription>
        {meeting && isCancelled(meeting) && (
          <p className="flex items-center gap-1.5 text-sm">
            <span aria-hidden className="size-2 rounded-full bg-destructive" />
            Cancelled
          </p>
        )}
      </DialogHeader>
      <DialogBody className="space-y-5">
        {isPending && <LoadingDisplay />}
        {error && !gone && <ErrorDisplay error={error} title="Couldn't load the meeting." />}
        {meeting && <MeetingFacts meeting={meeting} />}
        {meeting && <MeetingPeople meeting={meeting} />}
        {meeting && meeting.notes !== "" && <MeetingNotes notes={meeting.notes} />}
        {meeting && <CallNotesSection meeting={meeting} slot={slot} />}
      </DialogBody>
      {meeting && (
        <div className="border-t border-border pt-4">
          <MeetingActions meeting={meeting} slot={slot} />
        </div>
      )}
    </>
  );
};
