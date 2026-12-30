import { useLocalSearchParams } from "expo-router";

import { digestWeek } from "@nexul/client-core/shipped";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { ShippedFeed } from "@/components/shipped/ShippedFeed";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { useNotification } from "@/hooks/NotificationHooks";
import { useFetchShipped } from "@/hooks/ShippedHooks";
import { formatDate } from "@/lib/time";

const Said = ({ children }: { children: string }) => <Text className="px-5 py-2 text-label text-muted-foreground">{children}</Text>;

// A weekly digest notice opens here: its project's days, read again as the reader can see it now, like the web's pane.
export const ShippedDigestScreen = () => {
  const { notice: noticeId } = useLocalSearchParams<{ notice: string }>();
  const { data: notice, ...asked } = useNotification(noticeId);
  const projectId = notice?.subject_id;
  const week = notice ? digestWeek(notice) : undefined;
  const { data, error, isPending } = useFetchShipped(projectId, week && { since: week.since, until: week.until });
  const listed = !!data && data.tickets.length + data.deploys.length > 0;
  const header = (
    <>
      {notice && week && <RecordTitle title={notice.subject_title} meta={`${formatDate(week.since)} to ${formatDate(week.lastDay)}, as far as you can read it now.`} />}
      {error && <ErrorDisplay error={error} notFound="This project doesn't exist or you can't open it." className="pb-3.5" />}
    </>
  );

  return (
    <ProjectRevokedGate projectId={projectId}>
      <Screen title="Weekly digest">
        {!listed && (
          <ScreenFill>
            {header}
            {asked.isPending && <Skeleton message="Loading the digest" sub />}
            {asked.error && <ErrorDisplay error={asked.error} />}
            {notice === null && <Said>This digest isn&apos;t in your inbox.</Said>}
            {notice && isPending && <Skeleton message="Loading those days" sub />}
            {data && <Said>Nothing from those days is yours to read any more.</Said>}
          </ScreenFill>
        )}
        {listed && <ShippedFeed shipped={data} header={header} />}
      </Screen>
    </ProjectRevokedGate>
  );
};
