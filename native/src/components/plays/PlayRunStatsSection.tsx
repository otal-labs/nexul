import { View } from "react-native";

import { runWindowFigures, type PlayRunWindow } from "@nexul/client-core/playRunStats";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { Text } from "@/components/ui/text";
import { useFetchPlayRunStats } from "@/hooks/TrailHooks";

const RULE =
  "Succeeded means it ended done and the play didn't run on the same target again within a day, scheduled and doc-change runs aside. A run counts once a day has passed since it ended.";

const WindowLine = ({ window }: { window: PlayRunWindow }) => (
  <Text className="text-xs text-muted-foreground">
    <Text className="font-mono text-xs text-muted-foreground">{window.days} days</Text>
    {runWindowFigures(window).map((figure) => (
      <Text key={figure.label} className="text-xs text-muted-foreground">
        {" · "}
        {figure.leads && `${figure.label} `}
        <Text className="font-mono text-xs text-foreground tabular-nums">{figure.value}</Text>
        {!figure.leads && ` ${figure.label}`}
      </Text>
    ))}
  </Text>
);

// The web's week and month of the play's runs, counted over the runs the reader may open.
export const PlayRunStatsSection = ({ workspaceId, playId }: { workspaceId: string; playId: string }) => {
  const { data, error } = useFetchPlayRunStats(workspaceId, playId);
  return (
    <View className="gap-2">
      <Microheader className="px-1">How runs went</Microheader>
      {error && <ErrorDisplay error={error} className="px-0" />}
      {data && (
        <View className="gap-1.5 rounded-xl border border-border bg-card px-4 py-3">
          <WindowLine window={data.week} />
          <WindowLine window={data.month} />
          <Text className="text-xs text-muted-foreground">{RULE}</Text>
        </View>
      )}
    </View>
  );
};
