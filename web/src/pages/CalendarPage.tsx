import { CalendarFeedButton } from "@/components/calendar/CalendarFeedButton";
import { CalendarMonth } from "@/components/calendar/CalendarMonth";
import { CalendarToolbar } from "@/components/calendar/CalendarToolbar";
import { CalendarWeek } from "@/components/calendar/CalendarWeek";
import { MeetingDialog } from "@/components/calendar/MeetingDialog";
import { NewMeetingButton } from "@/components/calendar/NewMeetingButton";
import { Container } from "@/components/Container";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PageHeader } from "@/components/PageHeader";
import { useCalendarEntries } from "@/hooks/useCalendarEntries";
import { useWorkspaceCrumb } from "@/hooks/useCrumbs";

// The viewer's meetings and the tickets due, by month or week; the grid stands while its entries load, so stepping never shows a spinner.
export const CalendarPage = () => {
  const workspaceCrumb = useWorkspaceCrumb();
  const { view, days, byDay, error, empty } = useCalendarEntries();
  return (
    <Container className="flex min-h-full flex-col gap-4 py-8">
      <PageHeader crumbs={[workspaceCrumb]} title="Calendar" actions={
          <div className="flex items-center gap-2">
            <CalendarFeedButton />
            <NewMeetingButton />
          </div>
        } className="border-b-0 pb-0" />
      <CalendarToolbar empty={empty} />
      {error && <ErrorDisplay error={error} title="Couldn't load the calendar." />}
      {view === "month" && <CalendarMonth days={days} byDay={byDay} />}
      {view === "week" && <CalendarWeek days={days} byDay={byDay} />}
      <MeetingDialog />
    </Container>
  );
};
