import { LegendList } from "@legendapp/list/react-native";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RunnerRow } from "@/components/runners/RunnerRow";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Server } from "@/components/ui/glyphs";
import { useFetchRunners } from "@/hooks/RunnerHooks";
import type { Runner } from "@/models/Runner";

const renderRunner = ({ item }: { item: Runner }) => <RunnerRow runner={item} />;

const RunnerFeed = ({ runners }: { runners: Runner[] }) => {
  const { progressViewOffset: _pull, ...list } = useScreenList();
  const online = runners.filter((r) => r.connected).length;
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={runners}
      keyExtractor={(runner) => runner.id}
      estimatedItemSize={56}
      ListHeaderComponent={<RecordTitle title="Runners" meta={`${online} of ${runners.length} online`} />}
      renderItem={renderRunner}
    />
  );
};

export const RunnersScreen = () => {
  const { data, error, isPending } = useFetchRunners();
  const listed = !!data && data.length > 0;
  return (
    <Screen title="Runners">
      {!listed && (
        <ScreenFill>
          <RecordTitle title="Runners" />
          {isPending && <Skeleton message="Loading runners" mark={9} sub />}
          {error && <ErrorDisplay error={error} />}
          {data && !error && <EmptyState icon={Server} title="No runners yet" message="A runner is added from a machine's page on the web; it shows here once it connects." />}
        </ScreenFill>
      )}
      {listed && <RunnerFeed runners={data} />}
    </Screen>
  );
};
