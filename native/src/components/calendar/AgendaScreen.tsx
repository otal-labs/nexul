import { useRouter } from "expo-router";
import { useMemo } from "react";

import { AgendaFeed } from "@/components/calendar/AgendaFeed";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { CalendarDays, Rss } from "@/components/ui/glyphs";
import { useFetchDueTickets, useFetchMeetings } from "@/hooks/CalendarHooks";
import { agendaDays, dateOf } from "@/lib/agenda";
import { useToday } from "@/stores/clockStore";

// Meetings and due tickets for the next 30 days, by the day they fall on in the phone's own zone.
export const AgendaScreen = () => {
  const router = useRouter();
  const meetings = useFetchMeetings();
  const due = useFetchDueTickets();
  const today = useToday();
  const days = useMemo(
    () => (meetings.data && due.data ? agendaDays(meetings.data, due.data.items, dateOf(today)) : undefined),
    [meetings.data, due.data, today],
  );
  const error = meetings.error ?? due.error;
  const listed = !!days && days.length > 0;
  const title = <RecordTitle title="Calendar" meta="Next 30 days" className="pb-0" />;

  return (
    <Screen title="Calendar" actions={<CapsuleButton icon={Rss} label="Subscribe" onPress={() => router.push("/more/calendar/subscribe")} />}>
      {!listed && (
        <ScreenFill>
          {title}
          {!days && !error && <Skeleton message="Loading the calendar" className="pt-4" />}
          {error && <ErrorDisplay error={error} className="pt-4" />}
          {days && <EmptyState icon={CalendarDays} title="Nothing coming up" message="Meetings you're in and tickets due in the next 30 days show here." />}
        </ScreenFill>
      )}
      {listed && (
        <AgendaFeed
          days={days}
          today={today}
          header={
            <>
              {title}
              {error && <ErrorDisplay error={error} className="pt-4" />}
            </>
          }
          refreshing={meetings.isRefetching || due.isRefetching}
          onRefresh={() => void Promise.all([meetings.refetch(), due.refetch()])}
        />
      )}
    </Screen>
  );
};
