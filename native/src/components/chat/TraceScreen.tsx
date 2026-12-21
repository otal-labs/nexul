import { Stack, useLocalSearchParams } from "expo-router";
import CircleX from "lucide-react-native/icons/circle-x";
import { ScrollView, View } from "react-native";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useAttachmentTrace } from "@/hooks/AttachmentHooks";
import { cn } from "@/lib/utils";
import { attachmentPath } from "@/models/Attachment";

// A Playwright trace's steps as text, each with the error it ended in; the zip itself only leaves as a shared link.
export const TraceScreen = () => {
  const { id, name } = useLocalSearchParams<{ id: string; name?: string }>();
  const { data, error, isPending } = useAttachmentTrace(attachmentPath(id));
  return (
    <View className="flex-1 bg-background">
      <Stack.Screen options={{ title: name ?? "Trace" }} />
      {isPending && <LoadingDisplay message="Reading the trace" />}
      {error && <ErrorDisplay error={error} notFound="This file doesn't exist or was deleted." />}
      {data?.steps.length === 0 && <EmptyState size="compact" title="No steps" message="The trace recorded no steps." />}
      {data && data.steps.length > 0 && (
        <ScrollView contentContainerClassName="p-3 pb-8">
          <View className="overflow-hidden rounded-xl border border-border bg-card">
            {data.steps.map((step, i) => (
              <View key={i} className={cn("flex-row gap-3 px-3 py-2", i > 0 && "border-t border-border")}>
                <Text className="w-6 text-right font-mono text-xs text-muted-foreground tabular-nums">{i + 1}</Text>
                <View className="min-w-0 flex-1 gap-1">
                  <Text className="font-mono text-xs">{step.title}</Text>
                  {step.error && (
                    <View className="flex-row items-start gap-1">
                      <Icon as={CircleX} className="mt-0.5 size-3 text-destructive" />
                      <Text className="min-w-0 flex-1 font-mono text-xs text-destructive">{step.error}</Text>
                    </View>
                  )}
                </View>
              </View>
            ))}
            {data.truncated && <Text className="border-t border-border px-3 py-2 text-xs text-muted-foreground">Later steps left out</Text>}
          </View>
        </ScrollView>
      )}
    </View>
  );
};
