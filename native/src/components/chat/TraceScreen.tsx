import { LegendList } from "@legendapp/list/react-native";
import { useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import type { AttachmentTrace } from "@nexul/client-core/attachmentTrace";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CircleX, ListOrdered } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useAttachmentTrace } from "@/hooks/AttachmentHooks";
import { attachmentPath } from "@/models/Attachment";

type TraceStep = AttachmentTrace["steps"][number];

const stepRow = ({ item: step, index }: { item: TraceStep; index: number }) => (
  <View className="flex-row gap-3 px-5 py-2">
    <Text className="min-w-6 text-right text-row tabular-nums text-muted-foreground">{index + 1}</Text>
    <View className="min-w-0 flex-1 gap-1">
      <Text className="font-mono text-row text-soft-foreground">{step.title}</Text>
      {step.error && (
        <View className="flex-row items-start gap-1.5">
          <Icon as={CircleX} className="mt-px size-4 text-destructive" />
          <Text className="min-w-0 flex-1 font-mono text-row text-destructive">{step.error}</Text>
        </View>
      )}
    </View>
  </View>
);

const TraceSteps = ({ trace, name }: { trace: AttachmentTrace; name: string }) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  const failed = trace.steps.filter((step) => step.error).length;
  const count = `${trace.steps.length} ${trace.steps.length === 1 ? "step" : "steps"}`;
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={trace.steps}
      keyExtractor={(_step, i) => String(i)}
      estimatedItemSize={36}
      ListHeaderComponent={<RecordTitle title={name} meta={failed > 0 ? `${count}, ${failed} failed` : count} />}
      ListFooterComponent={trace.truncated ? <Text className="px-5 py-3 text-row text-muted-foreground">Later steps left out</Text> : null}
      renderItem={stepRow}
    />
  );
};

// A Playwright trace's steps as text, each with the error it ended in; the zip itself only leaves as a shared link.
export const TraceScreen = () => {
  const { id, name = "Trace" } = useLocalSearchParams<{ id: string; name?: string }>();
  const { data, error, isPending } = useAttachmentTrace(attachmentPath(id));
  return (
    <Screen title={name}>
      {!(data && data.steps.length > 0) && (
        <ScreenFill>
          <RecordTitle title={name} />
          {isPending && <Skeleton message="Reading the trace" />}
          {error && <ErrorDisplay error={error} notFound="This file doesn't exist or was deleted." />}
          {data && <EmptyState icon={ListOrdered} title="No steps" message="The trace recorded no steps." />}
        </ScreenFill>
      )}
      {data && data.steps.length > 0 && <TraceSteps trace={data} name={name} />}
    </Screen>
  );
};
