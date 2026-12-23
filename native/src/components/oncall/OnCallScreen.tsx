import Siren from "lucide-react-native/icons/siren";
import { FlatList, View } from "react-native";

import { onCallText, shownWeeks } from "@nexul/client-core/onCall";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { OnCallWeekCard } from "@/components/oncall/OnCallWeekCard";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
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
  const header = <ScreenHeader eyebrow={projects?.find((p) => p.id === projectId)?.name} title="On call" meta={data && onCallText(data, until)} />;
  return (
    <View className="flex-1 bg-background">
      {weeks.length === 0 && header}
      {isPending && <LoadingDisplay message="Loading who is on call" />}
      {error && <ErrorDisplay error={error} notFound="This project is gone or no longer shared with you." />}
      {data && !data.role_id && <EmptyState icon={Siren} title="No role is on call" message="Pick one in the project's settings in the web app." />}
      {data?.on_now && weeks.length === 0 && (
        <EmptyState icon={Siren} title="This server doesn't list the weeks" message="Update Nexul on the server to see each week and hand yours over." />
      )}
      {weeks.length > 0 && (
        <FlatList
          data={weeks}
          keyExtractor={(week) => week.starts_at}
          ListHeaderComponent={header}
          contentContainerClassName="gap-3 pb-6"
          renderItem={({ item }) => <OnCallWeekCard projectId={projectId} week={item} me={login} others={(data?.people ?? []).filter((p) => p !== item.login)} />}
          refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} />}
        />
      )}
    </View>
  );
};
