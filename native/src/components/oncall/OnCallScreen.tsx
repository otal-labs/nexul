import { onCallText, shownWeeks } from "@nexul/client-core/onCall";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { OnCallWeeksFeed } from "@/components/oncall/OnCallWeeksFeed";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Siren } from "@/components/ui/glyphs";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchOnCall } from "@/hooks/OnCallHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { formatDate, formatMessageTime } from "@/lib/time";

const until = (iso: string) => `${formatDate(iso)}, ${formatMessageTime(iso)}`;

// Who has each week of a project's rotation, the screen an on-call notice opens: a request is answered here.
export const OnCallScreen = ({ projectId }: { projectId: string }) => {
  const { data: projects } = useFetchProjects();
  const { data: me } = useFetchMe(true);
  const { data, error, isPending, isRefetching, refetch } = useFetchOnCall(projectId);
  const login = me?.user.login ?? "";
  const weeks = shownWeeks(data?.weeks ?? [], login);
  const header = (
    <>
      <RecordTitle eyebrow={projects?.find((p) => p.id === projectId)?.name} title="On call" meta={data && onCallText(data, until)} />
      {error && <ErrorDisplay error={error} notFound="This project is gone or no longer shared with you." className="pb-3.5" />}
    </>
  );
  return (
    <Screen title="On call">
      {weeks.length === 0 && (
        <ScreenFill>
          {header}
          {isPending && <Skeleton message="Loading who is on call" rows={5} mark={0} sub />}
          {data && !data.role_id && <EmptyState icon={Siren} title="No role is on call" message="Pick one in the project's settings in the web app." />}
          {data?.on_now && <EmptyState icon={Siren} title="This server doesn't list the weeks" message="Update Nexul on the server to see each week and hand yours over." />}
        </ScreenFill>
      )}
      {weeks.length > 0 && (
        <OnCallWeeksFeed projectId={projectId} weeks={weeks} me={login} people={data?.people} header={header} refreshing={isRefetching} onRefresh={() => void refetch()} />
      )}
    </Screen>
  );
};
