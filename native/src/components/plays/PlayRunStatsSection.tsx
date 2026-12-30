import { View } from "react-native";

import { RUN_STATS_RULE, runWindowFigures, type PlayRunWindow } from "@nexul/client-core/playRunStats";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { useFetchPlayRunStats } from "@/hooks/TrailHooks";

const WindowLine = ({ window }: { window: PlayRunWindow }) => (
  <Text className="text-label tabular-nums text-muted-foreground">
    <Text className="text-label font-medium">{window.days} days</Text>
    {runWindowFigures(window).map((figure) => (
      <Text key={figure.label} className="text-label text-muted-foreground">
        {" · "}
        {figure.leads && `${figure.label} `}
        <Text className="text-label tabular-nums">{figure.value}</Text>
        {!figure.leads && ` ${figure.label}`}
      </Text>
    ))}
  </Text>
);

// The web's week and month of the play's runs, counted over the runs the reader may open.
export const PlayRunStatsSection = ({ workspaceId, playId }: { workspaceId: string; playId: string }) => {
  const { data, error, isPending } = useFetchPlayRunStats(workspaceId, playId);
  return (
    <>
      {isPending && <Skeleton message="Loading how runs went" rows={2} className="px-4" />}
      {error && <ErrorDisplay error={error} className="px-4" />}
      {data && (
        <View className="gap-2 px-4 pb-3 pt-1">
          <WindowLine window={data.week} />
          <WindowLine window={data.month} />
          <Text className="text-row text-muted-foreground">{RUN_STATS_RULE}</Text>
        </View>
      )}
    </>
  );
};
