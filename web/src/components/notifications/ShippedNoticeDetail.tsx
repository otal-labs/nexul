import { Container } from "@/components/Container";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { ShippedList } from "@/components/shipped/ShippedList";
import { useFetchShipped } from "@/hooks/ShippedHooks";
import type { Notification } from "@/models/Notification";
import { formatShortDate } from "@/utils/TimeUtility";

const WEEK_MS = 7 * 24 * 60 * 60 * 1000;

// A digest notice is dated the end of its week, so the week is the seven days before it, read again as the reader now.
export const ShippedNoticeDetail = ({ notification }: { notification: Notification }) => {
  const until = notification.created_at;
  const since = new Date(new Date(until).getTime() - WEEK_MS).toISOString();
  const lastDay = new Date(new Date(until).getTime() - 1).toISOString();
  const { data, error, isPending } = useFetchShipped(notification.subject_id, { since, until });
  const empty = data && data.tickets.length + data.deploys.length === 0;
  return (
    <Container className="space-y-3 py-6">
      <header className="space-y-1">
        <h2 className="text-base font-medium text-balance">{notification.subject_title}</h2>
        <p className="text-sm text-muted-foreground">
          {formatShortDate(since)} to {formatShortDate(lastDay)}, as far as you can read it now.
        </p>
      </header>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {empty && <NoDataDisplay message="Nothing from that week is yours to read any more." />}
      {data && !empty && <ShippedList shipped={data} />}
    </Container>
  );
};
