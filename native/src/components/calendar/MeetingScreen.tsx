import { useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import { isCancelled, myReply } from "@nexul/client-core/calendar";

import { CallNotesSection } from "@/components/calendar/CallNotesSection";
import { MeetingChips } from "@/components/calendar/MeetingChips";
import { MeetingRepliesSection } from "@/components/calendar/MeetingRepliesSection";
import { MeetingReplyBar } from "@/components/calendar/MeetingReplyBar";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { KeyboardRoom } from "@/components/screen/KeyboardRoom";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, ScreenScroll } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchMeeting } from "@/hooks/CalendarHooks";
import { occurrenceEnd, timeRange } from "@/lib/meetingTime";
import { formatDayLabel } from "@/lib/time";

const GONE = "This meeting doesn't exist, or you're not in it.";

// One meeting, read-only but for the invitee's reply and its call notes; `at` is the occurrence the agenda opened, else the row's own start.
export const MeetingScreen = () => {
  const { id, at } = useLocalSearchParams<{ id: string; at?: string }>();
  const { data: meeting, error, isPending } = useFetchMeeting(id);
  const { data: me } = useFetchMe(true);
  const startsAt = at ?? meeting?.starts_at ?? "";
  // Only an invitee has a reply to give, and a cancelled meeting takes none.
  const reply = meeting && me && !isCancelled(meeting) ? myReply(meeting, me.user.id) : undefined;

  return (
    <KeyboardRoom>
      <Screen title={meeting?.title ?? "Meeting"} footer={meeting && me && reply && <MeetingReplyBar meeting={meeting} userId={me.user.id} reply={reply} />}>
        {!meeting && (
          <ScreenFill>
            {isPending && <RecordSkeleton message="Loading the meeting" />}
            {error && <ErrorDisplay error={error} notFound={GONE} />}
          </ScreenFill>
        )}
        {meeting && (
          <ScreenScroll>
            <RecordTitle title={meeting.title} meta={`${formatDayLabel(startsAt)} · ${timeRange(startsAt, occurrenceEnd(meeting, startsAt))}`} className="pb-3.5" />
            {error && <ErrorDisplay error={error} notFound={GONE} className="pb-3.5" />}
            <MeetingChips meeting={meeting} reply={reply} />
            {meeting.notes !== "" && (
              <Text selectable className="px-5 pt-4 text-body text-soft-foreground">
                {meeting.notes}
              </Text>
            )}
            <View className="gap-3.5 px-4 pt-4">
              {/* Without the occurrence a link named, a series' own start is its first one, weeks ago: no notes, as on the web. */}
              <CallNotesSection meeting={meeting} slot={meeting.repeats === "none" ? startsAt : (at ?? "")} />
              <MeetingRepliesSection meeting={meeting} />
            </View>
          </ScreenScroll>
        )}
      </Screen>
    </KeyboardRoom>
  );
};
